package nn

import (
	"fmt"
	"math"
	"runtime"
	"slices"
	"sync"
)

// Model is a network ready to run. Its arrays are reused, so only one Run may
// be going on at a time, and its results hold until the next.
type Model struct {
	input   []float32
	steps   []func()
	outputs [][]float32
}

// value is an array between operations. ONNX keeps pictures with the channels
// first; here a picture's channels are next to each other, which suits the
// multiplications. shape is as ONNX has it.
type value struct {
	shape   []int
	picture bool // shape is 1, channels, height, width, and data has channels last
	data    []float32
}

func (v value) size() (channels, height, width int) { return v.shape[1], v.shape[2], v.shape[3] }

// Load reads an ONNX file whose input is one float array of a fixed size.
func Load(file []byte) (model *Model, err error) {
	defer func() {
		if problem := recover(); problem != nil {
			model, err = nil, fmt.Errorf("can't use this model: %v", problem)
		}
	}()
	from := readGraph(file)
	model = &Model{}
	values := map[string]value{}
	for name, shape := range from.inputs {
		if _, stored := from.constants[name]; stored {
			continue
		}
		if model.input != nil {
			panic("more than one input")
		}
		model.input = make([]float32, product(shape))
		values[name] = value{shape: shape, data: model.input}
	}
	for _, operation := range from.nodes {
		values[operation.outputs[0]] = model.add(operation, from.constants, values)
	}
	for _, name := range from.outputs {
		result, ok := values[name]
		if !ok || result.picture {
			panic("no usable output " + name)
		}
		model.outputs = append(model.outputs, result.data)
	}
	return model, nil
}

// Input is where to put the numbers for the next Run.
func (m *Model) Input() []float32 { return m.input }

// Run works out the outputs, in the file's order.
func (m *Model) Run() [][]float32 {
	for _, step := range m.steps {
		step()
	}
	return m.outputs
}

// add plans one operation and returns where its result will be.
func (m *Model) add(n node, constants map[string]constant, values map[string]value) value {
	given := func(index int) value {
		found, ok := values[n.inputs[index]]
		if !ok {
			panic(fmt.Sprintf("%s before its input %s", n.op, n.inputs[index]))
		}
		return found
	}
	picture := func() value {
		in := given(0)
		if !in.picture {
			panic(n.op + " of something that isn't a picture")
		}
		return in
	}
	stored := func(index int) constant {
		if index >= len(n.inputs) || n.inputs[index] == "" {
			return constant{}
		}
		found, ok := constants[n.inputs[index]]
		if !ok {
			panic(fmt.Sprintf("%s with a changing %s", n.op, n.inputs[index]))
		}
		return found
	}
	like := func(in value) value {
		return value{shape: in.shape, picture: in.picture, data: make([]float32, len(in.data))}
	}
	image := func(channels, height, width int) value {
		return value{shape: []int{1, channels, height, width}, picture: true, data: make([]float32, channels*height*width)}
	}
	plan := func(step func()) { m.steps = append(m.steps, step) }

	switch n.op {
	case "Transpose":
		in := given(0)
		order := n.numbers("perm")
		turned := value{data: in.data, picture: !in.picture}
		for _, axis := range order {
			turned.shape = append(turned.shape, in.shape[axis])
		}
		// Only between the two ways to store a picture, where nothing has to move.
		if in.picture && !slices.Equal(order, []int{0, 2, 3, 1}) || !in.picture && !slices.Equal(order, []int{0, 3, 1, 2}) {
			panic(fmt.Sprintf("Transpose %v", order))
		}
		return turned

	case "Conv":
		in := picture()
		return m.convolve(n, in, stored(1), stored(2).floats, image)

	case "PRelu":
		in, slopes := picture(), stored(1).floats
		channels, height, width := in.size()
		if len(slopes) != channels {
			panic("PRelu without a slope per channel")
		}
		out := like(in)
		plan(func() {
			share(height, func(from, to int) {
				for at := from * width * channels; at < to*width*channels; at += channels {
					a, b := in.data[at:at+channels], out.data[at:at+channels]
					for c, slope := range slopes[:len(a)] {
						b[c] = max(a[c], 0) + slope*min(a[c], 0)
					}
				}
			})
		})
		return out

	case "Clip":
		in, low, high := given(0), stored(1).floats, stored(2).floats
		if len(low) != 1 || len(high) != 1 {
			panic("Clip without both limits")
		}
		out := like(in)
		plan(func() {
			for i, x := range in.data {
				out.data[i] = min(max(x, low[0]), high[0])
			}
		})
		return out

	case "Sigmoid":
		in := given(0)
		out := like(in)
		plan(func() {
			for i, x := range in.data {
				out.data[i] = float32(1 / (1 + math.Exp(-float64(x))))
			}
		})
		return out

	case "Add":
		a, b := given(0), given(1)
		if !slices.Equal(a.shape, b.shape) || a.picture != b.picture {
			panic("Add of different shapes")
		}
		out := like(a)
		plan(func() {
			other, sum := b.data[:len(a.data)], out.data[:len(a.data)]
			for i, x := range a.data {
				sum[i] = x + other[i]
			}
		})
		return out

	case "Pad":
		in, pads := picture(), stored(1).ints
		channels, height, width := in.size()
		// Only more channels, of zeros: ONNX lists what goes before, then after.
		if len(pads) != 8 || pads[5] < 0 || !slices.Equal(pads, []int{0, 0, 0, 0, 0, pads[5], 0, 0}) {
			panic(fmt.Sprintf("Pad by %v", pads))
		}
		wider := channels + pads[5]
		out := image(wider, height, width)
		plan(func() {
			for i := range height * width {
				copy(out.data[i*wider:], in.data[i*channels:(i+1)*channels])
			}
		})
		return out

	case "MaxPool":
		in := picture()
		channels, height, width := in.size()
		kernel, strides, pads := n.numbers("kernel_shape"), n.numbers("strides", 1, 1), n.numbers("pads", 0, 0, 0, 0)
		if !slices.Equal(kernel, []int{2, 2}) || !slices.Equal(strides, kernel) || slices.Max(pads) != 0 {
			panic("this MaxPool")
		}
		out := image(channels, height/2, width/2)
		plan(func() {
			for y := range height / 2 {
				for x := range width / 2 {
					at := (2*y*width + 2*x) * channels
					below := at + width*channels
					to := out.data[(y*(width/2)+x)*channels:][:channels]
					for c := range to {
						to[c] = max(in.data[at+c], in.data[at+channels+c], in.data[below+c], in.data[below+channels+c])
					}
				}
			}
		})
		return out

	case "GlobalAveragePool":
		in := picture()
		channels, height, width := in.size()
		out := image(channels, 1, 1)
		plan(func() {
			clear(out.data)
			for at := 0; at < len(in.data); at += channels {
				for c, x := range in.data[at : at+channels] {
					out.data[c] += x
				}
			}
			for c := range out.data {
				out.data[c] /= float32(height * width)
			}
		})
		return out

	case "Resize":
		in := picture()
		return m.enlarge(n, in, stored(2).floats, stored(3).ints, image)

	case "Squeeze":
		in := picture()
		channels, height, width := in.size()
		if height*width != 1 {
			panic("Squeeze of a picture")
		}
		return value{shape: []int{1, channels}, data: in.data}

	case "Reshape":
		in, shape := given(0), slices.Clone(stored(1).ints)
		if in.picture {
			panic("Reshape of a picture")
		}
		for i, size := range shape {
			if size == -1 {
				shape[i] = 1
				shape[i] = len(in.data) / product(shape)
			}
		}
		if product(shape) != len(in.data) {
			panic(fmt.Sprintf("Reshape to %v", shape))
		}
		return value{shape: shape, data: in.data}

	case "Concat":
		var parts [][]float32
		out := value{shape: slices.Clone(given(0).shape)}
		axis := n.numbers("axis")[0]
		if product(out.shape[:axis]) != 1 {
			panic("this Concat")
		}
		out.shape[axis] = 0
		for i := range n.inputs {
			in := given(i)
			if in.picture {
				panic("Concat of pictures")
			}
			parts = append(parts, in.data)
			out.shape[axis] += in.shape[axis]
		}
		out.data = make([]float32, product(out.shape))
		plan(func() {
			at := 0
			for _, part := range parts {
				at += copy(out.data[at:], part)
			}
		})
		return out

	case "Gemm":
		in, weights := given(0), stored(1)
		alpha, hasAlpha := n.floats["alpha"]
		beta, hasBeta := n.floats["beta"]
		if hasAlpha && alpha != 1 || hasBeta && beta != 1 || n.numbers("transA", 0)[0] != 0 || len(in.data) != weights.shape[n.numbers("transB", 0)[0]] {
			panic("this Gemm")
		}
		inputs := len(in.data)
		results := len(weights.floats) / inputs
		weight := func(to, from int) float32 { return weights.floats[from*results+to] }
		if n.numbers("transB", 0)[0] != 0 {
			weight = func(to, from int) float32 { return weights.floats[to*inputs+from] }
		}
		table := pack(inputs, results, weight, stored(2).floats)
		out := value{shape: []int{1, results}, data: make([]float32, results)}
		plan(func() { table.multiply(out.data, in.data, 1) })
		return out
	}
	panic("no operation " + n.op)
}

// convolve plans a convolution: over each channel by itself, or over all of them.
func (m *Model) convolve(n node, in value, kernel constant, bias []float32, image func(int, int, int) value) value {
	channels, height, width := in.size()
	pads, strides := n.numbers("pads", 0, 0, 0, 0), n.numbers("strides", 1, 1)
	if d := n.numbers("dilations", 1, 1); d[0] != 1 || d[1] != 1 || len(kernel.shape) != 4 {
		panic("this Conv")
	}
	filters, tall, wide := kernel.shape[0], kernel.shape[2], kernel.shape[3]
	top, left := pads[0], pads[1]
	rows := (height+pads[0]+pads[2]-tall)/strides[0] + 1
	columns := (width+pads[1]+pads[3]-wide)/strides[1] + 1
	out := image(filters, rows, columns)

	switch group := n.numbers("group", 1)[0]; {
	case group == channels && filters == channels:
		// weights[y*wide+x] has one weight per channel.
		weights := make([][]float32, tall*wide)
		for place := range weights {
			weights[place] = make([]float32, channels)
			for c := range channels {
				weights[place][c] = kernel.floats[c*tall*wide+place]
			}
		}
		if bias == nil {
			bias = make([]float32, channels)
		}
		m.steps = append(m.steps, func() {
			share(rows, func(from, to int) {
				for y := from; y < to; y++ {
					for x := range columns {
						sum := out.data[(y*columns+x)*channels:][:channels]
						copy(sum, bias)
						for ky := range tall {
							iy, ix := y*strides[0]-top+ky, x*strides[1]-left
							if iy < 0 || iy >= height {
								continue
							}
							first, last := max(0, -ix), min(wide, width-ix)
							row := in.data[(iy*width+ix+first)*channels:]
							accumulate(sum, row, weights[ky*wide+first:ky*wide+last])
						}
					}
				}
			})
		})
	case group == 1 && kernel.shape[1] == channels:
		// Laying out what each filter covers in a line makes this a multiplication
		// of matrices. For a filter of a single pixel it already is.
		covered := tall * wide * channels
		table := pack(covered, filters, func(to, from int) float32 {
			place, c := from/channels, from%channels
			return kernel.floats[(to*channels+c)*tall*wide+place]
		}, bias)
		single := covered == channels && strides[0] == 1 && strides[1] == 1
		m.steps = append(m.steps, func() {
			share(rows, func(from, to int) {
				if single {
					table.multiply(out.data[from*columns*filters:to*columns*filters], in.data[from*width*channels:], (to-from)*columns)
					return
				}
				line := make([]float32, columns*covered)
				for y := from; y < to; y++ {
					clear(line)
					for x := range columns {
						for ky := range tall {
							iy, ix := y*strides[0]-top+ky, x*strides[1]-left
							if iy < 0 || iy >= height {
								continue
							}
							first, last := max(0, -ix), min(wide, width-ix)
							copy(line[x*covered+(ky*wide+first)*channels:], in.data[(iy*width+ix+first)*channels:(iy*width+ix+last)*channels])
						}
					}
					table.multiply(out.data[y*columns*filters:(y+1)*columns*filters], line, columns)
				}
			})
		})
	default:
		panic(fmt.Sprintf("Conv in %d groups", group))
	}
	return out
}

// enlarge plans a bilinear Resize.
func (m *Model) enlarge(n node, in value, scales []float32, sizes []int, image func(int, int, int) value) value {
	channels, height, width := in.size()
	if n.texts["mode"] != "linear" || n.texts["coordinate_transformation_mode"] != "half_pixel" {
		panic("this Resize")
	}
	rows, columns := 0, 0
	if len(sizes) == 4 {
		rows, columns = sizes[2], sizes[3]
	} else if len(scales) == 4 {
		rows, columns = int(float32(height)*scales[2]), int(float32(width)*scales[3])
	} else {
		panic("Resize without a size")
	}
	type between struct {
		low, high int
		share     float32 // of high
	}
	places := func(from, to int) []between {
		all := make([]between, to)
		for i := range all {
			at := (float64(i)+0.5)*float64(from)/float64(to) - 0.5
			low := math.Floor(at)
			all[i] = between{min(max(int(low), 0), from-1), min(max(int(low)+1, 0), from-1), float32(at - low)}
		}
		return all
	}
	down, across := places(height, rows), places(width, columns)
	out := image(channels, rows, columns)
	m.steps = append(m.steps, func() {
		share(rows, func(from, to int) {
			for y := from; y < to; y++ {
				v := down[y]
				for x, h := range across {
					a := in.data[(v.low*width+h.low)*channels:][:channels]
					b := in.data[(v.low*width+h.high)*channels:][:channels]
					c := in.data[(v.high*width+h.low)*channels:][:channels]
					d := in.data[(v.high*width+h.high)*channels:][:channels]
					result := out.data[(y*columns+x)*channels:][:channels]
					for i := range result {
						upper := a[i] + h.share*(b[i]-a[i])
						lower := c[i] + h.share*(d[i]-c[i])
						result[i] = upper + v.share*(lower-upper)
					}
				}
			}
		})
	})
	return out
}

// workers is how many threads share the work. More would hardly be quicker for
// networks this small, and would leave less for everything else.
var workers = min(4, runtime.GOMAXPROCS(0))

// share splits count rows between the workers.
func share(count int, work func(from, to int)) {
	parts := min(workers, count)
	var wait sync.WaitGroup
	for part := 1; part < parts; part++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			work(part*count/parts, (part+1)*count/parts)
		}()
	}
	work(0, count/max(parts, 1))
	wait.Wait()
}
