package ink

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"toolazy/src/internal/notice"
	"toolazy/src/internal/tool"
	"toolazy/src/internal/wire"
)

// Ink is a drawing that stays on the screen, above every app, until it's erased.
// Unlike show's guide marks it is never drawn again as a whole: each stroke,
// shape or word is painted on top of what's there, as with a pen, and erasing a
// part paints again only the area it covered.

// Pen limits, in points.
const (
	penWidth, penThinnest, penWidest       = 1.5, 0.5, 12.0
	rubberWidth, rubberThinnest, rubberMax = 16.0, 2.0, 80.0
	letterSize, letterSmallest, letterMax  = 16.0, 8.0, 96.0
	penColor                               = "#1A42BF" // ballpoint blue
	// inkHeld is the most parts a drawing keeps track of.
	inkHeld = 3000
	// penSpeed is how fast the pen moves, in points a second, and penTime the
	// most a call spends moving it.
	penSpeed, penTime = 2400.0, 1200 * time.Millisecond
	penFrame          = 16 * time.Millisecond
)

// inkPart is something drawn, with what it's made of and where it is.
type inkPart struct {
	name, kind string
	inks       []Op
	area       Rect // what it touched on the screen
}

// Painter consumes append-only operations and clipped repairs.
type Painter interface {
	DrawInk(Op, Rect) Rect
	ClearInk(Rect)
	ShowNib(bool, Point, string)
}

// Scene retains named parts in paint order. Coordinates use the caller's
// space, which can differ from the logical output size.
type Scene struct {
	Bounds, Space Rect
	Host          Painter
	Check         func() error
	parts         []inkPart
}

// Stroke draws by hand: from where the last call ended, or from a new start. Only
// the new stretch is painted.
func (d *Scene) Stroke(to Point, width float64, color string, start bool) {
	d.stroke(to, inkPart{kind: "pen", inks: []Op{{Color: color, Width: width}}}, start)
}

// Rub erases by hand, as Stroke draws: only what it passes over. It's a part of the
// drawing like any other, so Undo brings back what it erased.
func (d *Scene) Rub(to Point, width float64, start bool) {
	d.stroke(to, inkPart{kind: "erase", inks: []Op{{Kind: Erase, Width: width}}}, start)
}

func (d *Scene) stroke(to Point, begun inkPart, start bool) {
	if start || len(d.parts) == 0 {
		if len(d.parts) >= inkHeld {
			return
		}
		d.parts = append(d.parts, begun)
	}
	part := &d.parts[len(d.parts)-1]
	if part.kind != begun.kind {
		return // the drawing was full when this began
	}
	line := &part.inks[0]
	line.Points = append(line.Points, to)
	stretch := *line
	stretch.Points = line.Points[max(0, len(line.Points)-2):]
	part.area = union(part.area, d.Host.DrawInk(stretch, Rect{}), !part.area.Empty())
}

// Undo takes away the newest part, and repairs only what was under it.
func (d *Scene) Undo() {
	last, index := len(d.parts)-1, -1
	d.eraseParts(func(inkPart) bool { index++; return index == last })
}

// Clear takes away everything.
func (d *Scene) Clear() {
	d.Host.ClearInk(Rect{})
	d.parts = nil
}

func convert(p Point, from, to Rect) Point {
	return Point{X: to.X + (p.X-from.X)*to.W/from.W, Y: to.Y + (p.Y-from.Y)*to.H/from.H}
}
func (d *Scene) toModel(p Point) Point { return convert(p, d.Bounds, d.Space) }
func union(a, b Rect, both bool) Rect {
	if !both {
		return b
	}
	left, top := min(a.X, b.X), min(a.Y, b.Y)
	return Rect{X: left, Y: top, W: max(a.X+a.W, b.X+b.W) - left, H: max(a.Y+a.H, b.Y+b.H) - top}
}
func parsePair(value any) (x, y float64, ok bool) {
	pair, _ := value.([]any)
	if len(pair) != 2 {
		return 0, 0, false
	}
	x, a := wire.Number(pair[0])
	y, b := wire.Number(pair[1])
	return x, y, a && b
}
func (d *Scene) check() error {
	if d.Check != nil {
		return d.Check()
	}
	return nil
}

// Apply validates a complete request before painting anything.
func (d *Scene) Apply(arguments map[string]any) (tool.Result, error) {
	if d.Bounds.Empty() || d.Space.Empty() {
		return tool.Result{}, fmt.Errorf("empty output")
	}
	if err := d.check(); err != nil {
		return tool.Result{}, err
	}
	for _, key := range []string{"clear", "animate"} {
		if v := arguments[key]; v != nil {
			if _, ok := v.(bool); !ok {
				return tool.Result{}, fmt.Errorf("%s must be boolean", key)
			}
		}
	}
	clear, _ := arguments["clear"].(bool)
	var remove []string
	if value, ok := arguments["remove"]; ok && value != nil {
		list, ok := value.([]any)
		for _, name := range list {
			text, isText := name.(string)
			ok = ok && isText && text != ""
			remove = append(remove, text)
		}
		if !ok {
			return tool.Result{}, notice.Errorf("remove must be a list of part names. Nothing was drawn.")
		}
	}
	items, _ := arguments["items"].([]any)
	if len(items) > inkHeld {
		return tool.Result{}, fmt.Errorf("too many items")
	}
	if value, ok := arguments["items"]; ok && value != nil && items == nil {
		return tool.Result{}, notice.Errorf("items must be a list. Nothing was drawn.")
	}
	if !clear && len(remove) == 0 && len(items) == 0 {
		return tool.Result{}, notice.Errorf("Give items to draw, remove to erase named parts, or clear=true.")
	}
	// Everything is checked before anything is drawn.
	parts := make([]inkPart, 0, len(items))
	for index, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			return tool.Result{}, notice.Errorf("Item %d must be an object. Nothing was drawn.", index+1)
		}
		part, err := d.inkPart(object)
		if err != nil {
			return tool.Result{}, notice.Errorf("Item %d: %v. Nothing was drawn.", index+1, err)
		}
		parts = append(parts, part)
	}
	if !clear {
		known := map[string]bool{}
		for _, part := range d.parts {
			known[part.name] = true
		}
		var missing []string
		for _, name := range remove {
			if !known[name] {
				missing = append(missing, fmt.Sprintf("%q", name))
			}
		}
		if len(missing) > 0 {
			return tool.Result{}, notice.Errorf("No part is named %s. %s Nothing was drawn.", strings.Join(missing, ", "), d.inkNames())
		}
		if len(d.parts)+len(parts) > inkHeld {
			return tool.Result{}, notice.Errorf("The drawing is full. Erase parts, or clear it, first. Nothing was drawn.")
		}
	}

	var said []string
	if clear {
		d.Host.ClearInk(Rect{})
		d.parts = nil
		said = append(said, "Cleared the drawing.")
	}
	if len(remove) > 0 && !clear {
		d.eraseParts(func(part inkPart) bool { return slices.Contains(remove, part.name) })
		said = append(said, fmt.Sprintf("Erased %s.", strings.Join(remove, ", ")))
	}
	animate := true
	if value, ok := arguments["animate"].(bool); ok {
		animate = value
	}
	drawn, err := d.drawParts(parts, animate)
	if drawn > 0 {
		said = append(said, fmt.Sprintf("Drew %d %s on top; the rest stays as it was.", drawn, plural(drawn, "part", "parts")))
	}
	if err != nil {
		return tool.Result{Text: strings.Join(said, " ")}, err
	}
	if len(d.parts) > 0 {
		said = append(said, d.inkNames())
	}
	return tool.Result{Text: strings.Join(said, " ")}, nil
}

func plural(count int, one, many string) string {
	if count == 1 {
		return one
	}
	return many
}

// inkNames lists the named parts, for erasing or replacing them later.
func (d *Scene) inkNames() string {
	var named []string
	for _, part := range d.parts {
		if part.name == "" {
			continue
		}
		from, to := d.toModel(Point{X: part.area.X, Y: part.area.Y}), d.toModel(Point{X: part.area.X + part.area.W, Y: part.area.Y + part.area.H})
		named = append(named, fmt.Sprintf("%s (%s, %d,%d to %d,%d)", part.name, part.kind, int(from.X), int(from.Y), int(to.X), int(to.Y)))
	}
	if len(named) == 0 {
		return "No part has a name."
	}
	return "Named parts: " + strings.Join(named, "; ") + "."
}

// eraseParts takes parts away, painting again only the area they covered, from
// what's left there.
func (d *Scene) eraseParts(gone func(inkPart) bool) {
	var damage []Rect
	kept := d.parts[:0]
	for _, part := range d.parts {
		if gone(part) {
			if !part.area.Empty() {
				damage = append(damage, part.area)
			}
			continue
		}
		kept = append(kept, part)
	}
	clear(d.parts[len(kept):])
	d.parts = kept
	for _, area := range damage {
		d.Host.ClearInk(area)
		for _, part := range d.parts {
			if overlaps(part.area, area) {
				for _, ink := range part.inks {
					d.Host.DrawInk(ink, area)
				}
			}
		}
	}

}
func overlaps(a, b Rect) bool {
	return a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H
}

// drawParts paints parts on top of the drawing, the way a pen would: a stretch
// at a time, with the pen's tip where the ink is going.
func (d *Scene) drawParts(parts []inkPart, animate bool) (int, error) {
	started := time.Now()
	length := 0.0
	for _, part := range parts {
		for _, ink := range part.inks {
			length += pathLength(ink.Points)
		}
	}
	// Long drawings go faster, so no call takes long.
	step := max(penSpeed*penFrame.Seconds(), length/(penTime.Seconds()/penFrame.Seconds()))
	defer d.Host.ShowNib(false, Point{}, "")
	for index, part := range parts {
		if part.name != "" {
			// The same name again replaces that part.
			name := part.name
			d.eraseParts(func(old inkPart) bool { return old.name == name })
		}
		var area Rect
		for inkIndex, ink := range part.inks {
			var reached []Point // the last point drawn
			for _, piece := range stretches(ink, step, animate) {
				touched := d.Host.DrawInk(piece, Rect{})
				area = union(area, touched, !area.Empty())
				if len(piece.Points) > 0 {
					if len(reached) == 0 {
						reached = append(reached, piece.Points[0])
					}
					reached = append(reached, piece.Points[1:]...)
				}
				if animate && len(piece.Points) > 0 && time.Since(started) < penTime {
					d.Host.ShowNib(true, piece.Points[len(piece.Points)-1], ink.Color)
					time.Sleep(penFrame)
				}
				if err := d.check(); err != nil {
					// Stopped: what's drawn stays, and is known, as far as it got.
					kept := part
					kept.inks = slices.Clone(part.inks[:inkIndex])
					ink.Points = reached
					kept.inks, kept.area = append(kept.inks, ink), area
					d.parts = append(d.parts, kept)
					return index, err
				}
			}
		}
		part.area = area
		d.parts = append(d.parts, part)
	}
	return len(parts), nil
}

// stretches cuts a stroke into pieces about step points long, each starting
// where the last ended, so that together they are the same line.
func stretches(ink Op, step float64, animate bool) []Op {
	if !animate || ink.Kind == Text || len(ink.Points) < 2 {
		return []Op{ink}
	}
	// Insert samples for long two-point lines so they animate too.
	points := []Point{ink.Points[0]}
	for _, end := range ink.Points[1:] {
		start := points[len(points)-1]
		n := max(1, int(math.Ceil(distance(start, end)/step)))
		for j := 1; j < n; j++ {
			t := float64(j) / float64(n)
			points = append(points, Point{X: start.X + t*(end.X-start.X), Y: start.Y + t*(end.Y-start.Y)})
		}
		points = append(points, end)
	}
	ink.Points = points
	var pieces []Op
	start, travelled := 0, 0.0
	for index := 1; index < len(ink.Points); index++ {
		travelled += distance(ink.Points[index-1], ink.Points[index])
		if travelled >= step || index == len(ink.Points)-1 {
			piece := ink
			piece.Points = ink.Points[start : index+1]
			pieces = append(pieces, piece)
			start, travelled = index, 0
		}
	}
	return pieces
}

func distance(a, b Point) float64 { return math.Hypot(b.X-a.X, b.Y-a.Y) }

func pathLength(points []Point) (length float64) {
	for index := 1; index < len(points); index++ {
		length += distance(points[index-1], points[index])
	}
	return length
}

// MARK: Parts

// inkPart reads one item: a stroke, a shape, words or an eraser.
func (d *Scene) inkPart(item map[string]any) (inkPart, error) {
	kind, _ := item["kind"].(string)
	name, _ := item["name"].(string)
	if utf8.RuneCountInString(name) > 60 {
		return inkPart{}, fmt.Errorf("a name can have at most 60 characters")
	}
	color, err := inkColor(item["color"])
	if err != nil {
		return inkPart{}, err
	}
	width, err := bounded(item["width"], "width", penWidth, penThinnest, penWidest)
	if kind == "erase" {
		width, err = bounded(item["width"], "width", rubberWidth, rubberThinnest, rubberMax)
	}
	if err != nil {
		return inkPart{}, err
	}
	part := inkPart{name: name, kind: kind}
	stroke := func(points []Point) Op {
		return Op{Kind: Stroke, Points: points, Color: color, Width: width}
	}
	switch kind {
	case "pen", "line":
		points, err := d.inkPoints(item["points"], 2)
		if err != nil {
			return inkPart{}, err
		}
		if kind == "pen" {
			points = smooth(points)
		}
		part.inks = []Op{stroke(points)}
	case "circle":
		center, err := d.inkPoint(item["at"], "at")
		if err != nil {
			return inkPart{}, err
		}
		radius, ok := wire.Number(item["radius"])
		if !ok || radius <= 0 || radius > 2*max(d.Space.W, d.Space.H) {
			return inkPart{}, fmt.Errorf("a circle needs a radius above 0")
		}
		radius = d.inkLength(radius)
		var points []Point
		// Enough points that a thin line looks round, starting at the top as a
		// hand would.
		count := int(min(180, max(24, radius/2)))
		for index := 0; index <= count; index++ {
			angle := -math.Pi/2 + 2*math.Pi*float64(index)/float64(count)
			points = append(points, Point{X: center.X + radius*math.Cos(angle), Y: center.Y + radius*math.Sin(angle)})
		}
		part.inks = []Op{stroke(points)}
	case "box":
		from, err := d.inkPoint(item["at"], "at")
		if err != nil {
			return inkPart{}, err
		}
		to, err := d.inkPoint(item["to"], "to")
		if err != nil {
			return inkPart{}, err
		}
		part.inks = []Op{stroke([]Point{from, {X: to.X, Y: from.Y}, to, {X: from.X, Y: to.Y}, from})}
	case "arrow":
		var points []Point
		if item["points"] != nil {
			points, err = d.inkPoints(item["points"], 2)
		} else {
			var from, to Point
			if from, err = d.inkPoint(item["at"], "at"); err == nil {
				to, err = d.inkPoint(item["to"], "to")
			}
			points = []Point{from, to}
		}
		if err != nil {
			return inkPart{}, err
		}
		tip, back := points[len(points)-1], points[len(points)-2]
		if tip == back {
			return inkPart{}, fmt.Errorf("an arrow needs its last two points apart")
		}
		heading := math.Atan2(tip.Y-back.Y, tip.X-back.X)
		head := min(18, max(9, 6*width))
		barb := func(turn float64) Point {
			return Point{X: tip.X - head*math.Cos(heading+turn), Y: tip.Y - head*math.Sin(heading+turn)}
		}
		part.inks = []Op{stroke(points), stroke([]Point{barb(0.45), tip, barb(-0.45)})}
	case "text":
		at, err := d.inkPoint(item["at"], "at")
		if err != nil {
			return inkPart{}, err
		}
		text, _ := item["text"].(string)
		if strings.TrimSpace(text) == "" || utf8.RuneCountInString(text) > 500 {
			return inkPart{}, fmt.Errorf("text needs 1 to 500 characters of text")
		}
		size, err := bounded(item["size"], "size", letterSize, letterSmallest, letterMax)
		if err != nil {
			return inkPart{}, err
		}
		font, _ := item["font"].(string)
		if len(font) > 128 {
			return inkPart{}, fmt.Errorf("font is too long")
		}
		part.inks = []Op{{Kind: Text, Area: Rect{X: at.X, Y: at.Y}, Text: text, Font: font, Color: color, Size: size}}
	case "erase":
		if item["points"] != nil {
			points, err := d.inkPoints(item["points"], 1)
			if err != nil {
				return inkPart{}, err
			}
			part.inks = []Op{{Kind: Erase, Points: points, Width: width}}
			break
		}
		from, err := d.inkPoint(item["at"], "at")
		if err != nil {
			return inkPart{}, fmt.Errorf("an eraser needs points to rub along, or at and to for an area")
		}
		to, err := d.inkPoint(item["to"], "to")
		if err != nil {
			return inkPart{}, err
		}
		area := union(Rect{X: from.X, Y: from.Y}, Rect{X: to.X, Y: to.Y}, true)
		if area.Empty() {
			return inkPart{}, fmt.Errorf("an area to erase needs width and height")
		}
		part.inks = []Op{{Kind: Erase, Area: area}}
	case "":
		return inkPart{}, fmt.Errorf("give its kind: pen, line, circle, box, arrow, text or erase")
	default:
		return inkPart{}, fmt.Errorf("unknown kind %q: use pen, line, circle, box, arrow, text or erase", kind)
	}
	return part, nil
}

// inkPoint reads a position as the model gives it, and puts it on the screen.
func (d *Scene) inkPoint(value any, what string) (Point, error) {
	x, y, ok := parsePair(value)
	if !ok {
		return Point{}, fmt.Errorf("%s must be [x,y]", what)
	}
	return d.onScreen(x, y)
}

func (d *Scene) onScreen(x, y float64) (Point, error) {
	space := d.Space
	if x < space.X || y < space.Y || x > space.X+space.W || y > space.Y+space.H {
		return Point{}, fmt.Errorf("%v,%v is off the screen, which is %v×%v", x, y, space.W, space.H)
	}
	return convert(Point{X: x, Y: y}, space, d.Bounds), nil
}

func (d *Scene) inkPoints(value any, least int) ([]Point, error) {
	list, ok := value.([]any)
	if !ok || len(list) < least || len(list) > 2000 {
		return nil, fmt.Errorf("points must be a list of %d to 2000 [x,y] pairs", least)
	}
	points := make([]Point, 0, len(list))
	for _, value := range list {
		point, err := d.inkPoint(value, "each point")
		if err != nil {
			return nil, err
		}
		points = append(points, point)
	}
	return points, nil
}

// inkLength puts a length the model gives on the screen.
func (d *Scene) inkLength(length float64) float64 {
	return length * d.Bounds.W / d.Space.W
}

func bounded(value any, what string, usual, least, most float64) (float64, error) {
	if value == nil {
		return usual, nil
	}
	number, ok := wire.Number(value)
	if !ok || number < least || number > most {
		return 0, fmt.Errorf("%s must be from %v to %v", what, least, most)
	}
	return number, nil
}

func inkColor(value any) (string, error) {
	if value == nil {
		return penColor, nil
	}
	text, _ := value.(string)
	if len(text) != 7 || text[0] != '#' || strings.Trim(strings.ToUpper(text[1:]), "0123456789ABCDEF") != "" {
		return "", fmt.Errorf("color must be #RRGGBB")
	}
	return strings.ToUpper(text), nil
}

// smooth rounds off the corners of a hand-drawn stroke, keeping its ends.
func smooth(points []Point) []Point {
	for range 2 {
		if len(points) < 3 || len(points) > 1000 {
			return points
		}
		rounder := []Point{points[0]}
		for index := 0; index+1 < len(points); index++ {
			a, b := points[index], points[index+1]
			rounder = append(rounder,
				Point{X: 0.75*a.X + 0.25*b.X, Y: 0.75*a.Y + 0.25*b.Y},
				Point{X: 0.25*a.X + 0.75*b.X, Y: 0.25*a.Y + 0.75*b.Y})
		}
		points = append(rounder, points[len(points)-1])
	}
	return points
}
