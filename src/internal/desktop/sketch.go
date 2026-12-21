//go:build darwin

package desktop

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"toolazy/src/internal/mac"
	"toolazy/src/internal/notice"
	"toolazy/src/internal/phrase"
	"toolazy/src/internal/tool"
	"toolazy/src/internal/wire"
)

// drawing is what the show tool asks for.
type drawing struct {
	shapes  []any
	seconds float64
	// add keeps what's drawn already. A shape with the name of a part replaces it.
	add bool
	// remove and moves change parts of what's drawn, by name.
	remove []string
	moves  []shift
	// place, if not nil, puts the shapes in an area of their own: beside something
	// or over it. Their positions are then from its top left.
	place map[string]any
}

// shift moves a part by so much, in the model's units.
type shift struct {
	name   string
	dx, dy float64
}

// parseDrawing reads the show tool's arguments.
func parseDrawing(arguments map[string]any) (drawing, error) {
	request := drawing{seconds: 10}
	request.add, _ = arguments["append"].(bool)
	if value, ok := wire.Number(arguments["seconds"]); ok {
		request.seconds = value
	}
	if value := arguments["remove"]; value != nil {
		list, ok := value.([]any)
		for _, item := range list {
			name, isText := item.(string)
			if !isText || strings.TrimSpace(name) == "" {
				ok = false
				break
			}
			request.remove = append(request.remove, strings.TrimSpace(name))
		}
		if !ok {
			return request, notice.Errorf(`remove must be a list of part names, such as ["title"].`)
		}
	}
	if value := arguments["move"]; value != nil {
		list, ok := value.([]any)
		for _, item := range list {
			object, _ := item.(map[string]any)
			name, _ := object["name"].(string)
			dx, dy, paired := parsePair(object["by"])
			if strings.TrimSpace(name) == "" || !paired {
				ok = false
				break
			}
			request.moves = append(request.moves, shift{strings.TrimSpace(name), dx, dy})
		}
		if !ok {
			return request, notice.Errorf(`move must be a list such as [{"name":"title","by":[0,40]}].`)
		}
	}
	if value := arguments["place"]; value != nil {
		place, ok := value.(map[string]any)
		if !ok {
			return request, notice.Errorf(`place must be an object, such as {"beside":12,"size":[300,240]}.`)
		}
		request.place = place
	}
	switch shapes := arguments["shapes"].(type) {
	case []any:
		request.shapes = shapes
	case nil:
		if len(request.remove) == 0 && len(request.moves) == 0 {
			return request, notice.Errorf("shapes must be an array of objects. An empty one clears the drawing.")
		}
	default:
		return request, notice.Errorf("shapes must be an array of objects")
	}
	return request, nil
}

// draw carries out the show tool. Everything is checked before anything changes.
func (d *Desktop) draw(request drawing) (tool.Result, error) {
	if err := d.prepare(); err != nil {
		return tool.Result{}, err
	}
	changes := len(request.remove) > 0 || len(request.moves) > 0
	// An empty list clears everything, appended to or not.
	keeps := request.add && len(request.shapes) > 0 || changes
	existing := map[string]bool{}
	if keeps {
		existing = d.marks.names()
	}
	var report []string
	shapes := request.shapes
	var area mac.Rect
	if request.place != nil {
		var said string
		var err error
		if area, said, err = d.placement(request.place); err != nil {
			return tool.Result{}, err
		}
		report = append(report, said)
		corner := d.toModel(mac.Point{X: area.X, Y: area.Y})
		shapes = make([]any, len(request.shapes))
		for index, item := range request.shapes {
			shape, _ := item.(map[string]any)
			shapes[index] = offset(shape, corner.X, corner.Y)
		}
	}

	var pins []pinned
	var notes []mac.Mark
	abandon := func(err error) (tool.Result, error) {
		for _, pin := range pins {
			if pin.subject != nil {
				pin.subject.Release()
			}
		}
		return tool.Result{}, err
	}
	drawn := map[string]bool{}
	var links [][2]string
	for _, item := range shapes {
		shape, ok := item.(map[string]any)
		if !ok {
			return abandon(notice.Errorf("shapes must be an array of objects"))
		}
		style, err := drawingStyle(shape)
		if err != nil {
			return abandon(err)
		}
		name := ""
		if value, ok := shape["name"].(string); ok {
			name = phrase.Clipped(phrase.OneLine(strings.TrimSpace(value)), 60)
		}
		if link, ok := shape["link"]; ok && link != nil {
			pin, err := linkOf(shape, link)
			if err != nil {
				return abandon(err)
			}
			pin.mark.Style, pin.name = style, name
			pins, links = append(pins, pin), append(links, pin.link)
			continue
		}
		if shape["shape"] == "line" {
			line, err := d.line(shape)
			if err != nil {
				return abandon(err)
			}
			for i := range line {
				line[i].mark.Style, line[i].name = style, name
			}
			pins = append(pins, line...)
			drawn[name] = true
			continue
		}
		// Words go inside a box drawn by position, as in a diagram or a mockup.
		// Around something on the screen, they'd cover it.
		style.Inside = shape["shape"] == "box" && shape["id"] == nil
		pin, err := d.mark(shape)
		if err != nil {
			return abandon(err)
		}
		pin.mark.Style, pin.name = style, name
		if shape["shape"] == "note" {
			notes = append(notes, pin.mark)
		} else {
			pins = append(pins, pin)
			drawn[name] = true
		}
	}
	known := func(name string) bool { return drawn[name] || existing[name] }
	for _, link := range links {
		for _, name := range link {
			if !known(name) {
				return abandon(notice.Errorf("There's no part named %q to join. %s", name, partsList(existing, drawn)))
			}
		}
	}
	for _, name := range request.remove {
		if !existing[name] {
			return abandon(notice.Errorf("There's no part named %q to remove. %s", name, partsList(existing, nil)))
		}
	}
	for _, move := range request.moves {
		if !existing[move.name] {
			return abandon(notice.Errorf("There's no part named %q to move. %s", move.name, partsList(existing, nil)))
		}
	}

	// Nothing can fail from here on.
	if !keeps {
		d.sketches = nil
	}
	if name := placeName(request.place); name != "" {
		if d.sketches == nil {
			d.sketches = map[string]mac.Rect{}
		}
		d.sketches[name] = area
	}
	if len(request.remove) > 0 {
		d.marks.remove(request.remove)
		report = append(report, "Removed "+strings.Join(request.remove, ", ")+".")
	}
	if len(request.moves) > 0 {
		scaleX, scaleY := d.screen.Bounds.W/d.modelSpace().W, d.screen.Bounds.H/d.modelSpace().H
		for _, move := range request.moves {
			d.marks.move(move.name, move.dx*scaleX, move.dy*scaleY)
		}
		report = append(report, "Moved them.")
	}
	until := time.Now().Add(time.Duration(min(max(request.seconds, 10), 600) * float64(time.Second)))
	if len(shapes) > 0 || !changes {
		d.marks.update(pins, until, keeps && len(shapes) > 0)
	}
	if !keeps || len(notes) > 0 {
		d.host.ShowNotes(notes)
	}
	if len(shapes) == 0 && !changes {
		return tool.Result{Text: "Cleared."}, nil
	}
	if names := d.marks.names(); len(names) > 0 {
		report = append(report, partsList(names, nil))
	}
	return tool.Result{Text: strings.TrimSpace("Shown to the user. " + strings.Join(report, " "))}, nil
}

// partsList names the parts that can be changed.
func partsList(parts ...map[string]bool) string {
	var names []string
	for _, set := range parts {
		for name := range set {
			if name != "" {
				names = append(names, strconv.Quote(name))
			}
		}
	}
	if len(names) == 0 {
		return "No part of the drawing has a name."
	}
	slices.Sort(names)
	return "Parts by name: " + strings.Join(slices.Compact(names), ", ") + "."
}

// linkOf is a line or arrow joining two parts, by name.
func linkOf(shape map[string]any, value any) (pinned, error) {
	list, _ := value.([]any)
	var link [2]string
	for index := range link {
		if len(list) == 2 {
			link[index], _ = list[index].(string)
		}
		if strings.TrimSpace(link[index]) == "" {
			return pinned{}, notice.Errorf(`link must be two part names, such as ["api","database"].`)
		}
		link[index] = strings.TrimSpace(link[index])
	}
	kind := mac.Connector
	switch shape["shape"] {
	case "arrow":
	case "line":
		kind = mac.Line
	default:
		return pinned{}, notice.Errorf("Only an arrow or a line can link two parts.")
	}
	return pinned{mark: mac.Mark{Kind: kind, Label: phrase.Clipped(captionOf(shape), 300)}, link: link}, nil
}

// offset moves a shape's positions by x, y, for a sketch that has an area of its
// own. What's given by id stays on its element.
func offset(shape map[string]any, x, y float64) map[string]any {
	moved := make(map[string]any, len(shape))
	number := func(value float64) json.Number { return json.Number(strconv.FormatFloat(value, 'f', -1, 64)) }
	pair := func(value any) any {
		if px, py, ok := parsePair(value); ok {
			return []any{number(px + x), number(py + y)}
		}
		return value
	}
	for key, value := range shape {
		switch key {
		case "at", "to":
			moved[key] = pair(value)
		case "points":
			list, _ := value.([]any)
			points := make([]any, len(list))
			for index, point := range list {
				points[index] = pair(point)
			}
			moved[key] = points
		default:
			moved[key] = value
		}
	}
	for _, keys := range [][2]string{{"x", "y"}, {"to_x", "to_y"}} {
		if px, okX := wire.Number(shape[keys[0]]); okX {
			if py, okY := wire.Number(shape[keys[1]]); okY {
				moved[keys[0]], moved[keys[1]] = number(px+x), number(py+y)
			}
		}
	}
	return moved
}

// placeName is what a sketch is called, or "".
func placeName(place map[string]any) string {
	name, _ := place["name"].(string)
	return strings.TrimSpace(name)
}

// placement is the area a sketch goes in, in global points, and what to tell the
// model about it. It changes nothing: the rest of the request may turn out invalid.
func (d *Desktop) placement(place map[string]any) (mac.Rect, string, error) {
	name := placeName(place)
	besideValue, beside := place["beside"]
	overValue, over := place["over"]
	if beside && besideValue == nil {
		beside = false
	}
	if over && overValue == nil {
		over = false
	}
	if !beside && !over {
		if area, ok := d.sketches[name]; ok && name != "" {
			return area, fmt.Sprintf("In sketch %q, from %s.", name, d.position(mac.Point{X: area.X, Y: area.Y})), nil
		}
		if name != "" {
			return mac.Rect{}, "", notice.Errorf("There's no sketch named %q. Give place beside or over, with that name, to start one.", name)
		}
		return mac.Rect{}, "", notice.Errorf(`place needs beside or over: an element's id, or an area as [[x,y],[x,y]].`)
	}
	value := besideValue
	if over {
		value = overValue
	}
	target, what, err := d.placeTarget(value)
	if err != nil {
		return mac.Rect{}, "", err
	}
	area, side := target, "over"
	if beside {
		space := d.modelSpace()
		width, height := 320.0, 320.0
		if w, h, ok := parsePair(place["size"]); ok && w > 0 && h > 0 {
			width, height = w, h
		}
		width *= d.screen.Bounds.W / space.W
		height *= d.screen.Bounds.H / space.H
		var avoid []mac.Rect
		for _, element := range d.last.elements {
			// What holds the target, such as the page it's on, is no reason to go
			// elsewhere: everything beside it is in there too.
			if !element.Frame.Intersection(target).Empty() && element.Frame.W*element.Frame.H > target.W*target.H {
				continue
			}
			avoid = append(avoid, element.Frame)
		}
		area, side = freeSpot(target, width, height, d.screen.Bounds, avoid)
	}
	said := fmt.Sprintf("Sketched %s %s, from %s to %s on the screen.", side, what,
		d.position(mac.Point{X: area.X, Y: area.Y}), d.position(mac.Point{X: area.X + area.W, Y: area.Y + area.H}))
	if name != "" {
		said += fmt.Sprintf(` To change it in its own coordinates, give place {"name":%q}.`, name)
	}
	return area, said, nil
}

// placeTarget is the area beside or over which a sketch goes: an element, or an
// area given by two corners.
func (d *Desktop) placeTarget(value any) (mac.Rect, string, error) {
	if id, ok := wire.Integer(value); ok {
		at, err := d.locate(Target{HasID: true, ID: id})
		if err != nil {
			return mac.Rect{}, "", err
		}
		return at.frame, fmt.Sprintf("[%d]", id), nil
	}
	corners, _ := value.([]any)
	if len(corners) == 2 {
		x1, y1, ok1 := parsePair(corners[0])
		x2, y2, ok2 := parsePair(corners[1])
		if ok1 && ok2 {
			a, b := d.within(x1, y1), d.within(x2, y2)
			area := mac.Rect{X: min(a.X, b.X), Y: min(a.Y, b.Y), W: math.Abs(b.X - a.X), H: math.Abs(b.Y - a.Y)}
			if !area.Empty() {
				return area, "the area given", nil
			}
		}
	}
	return mac.Rect{}, "", notice.Errorf("beside and over take an element's id, or an area as two corners: [[x,y],[x,y]].")
}

// freeSpot is where an area of width by height fits beside target on the screen,
// covering as little of what else is there as it can, and which side it's on. It
// never covers the target if there's any way not to.
func freeSpot(target mac.Rect, width, height float64, screen mac.Rect, avoid []mac.Rect) (mac.Rect, string) {
	const gap, margin = 24, 8
	width, height = min(width, screen.W-2*margin), min(height, screen.H-2*margin)
	candidates := []struct {
		side string
		area mac.Rect
	}{
		{"to the right of", mac.Rect{X: target.X + target.W + gap, Y: target.Y, W: width, H: height}},
		{"to the left of", mac.Rect{X: target.X - gap - width, Y: target.Y, W: width, H: height}},
		{"below", mac.Rect{X: target.X, Y: target.Y + target.H + gap, W: width, H: height}},
		{"above", mac.Rect{X: target.X, Y: target.Y - gap - height, W: width, H: height}},
	}
	best, bestSide, least := mac.Rect{}, "", math.Inf(1)
	for _, candidate := range candidates {
		area := candidate.area
		area.X = min(max(area.X, screen.X+margin), screen.X+screen.W-margin-width)
		area.Y = min(max(area.Y, screen.Y+margin), screen.Y+screen.H-margin-height)
		covered := 0.0
		for _, other := range avoid {
			shared := area.Intersection(other)
			covered += max(shared.W, 0) * max(shared.H, 0)
		}
		if shared := area.Intersection(target); !shared.Empty() {
			covered += 1e12 + shared.W*shared.H
		}
		if covered < least {
			best, bestSide, least = area, candidate.side, covered
		}
	}
	return best, bestSide
}
