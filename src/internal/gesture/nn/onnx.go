// Package nn runs small convolutional networks from ONNX files, in plain Go. It
// knows only what the hand models need, and refuses anything else when loading.
package nn

import (
	"encoding/binary"
	"fmt"
	"math"
)

// ONNX files are protocol buffers. Only the fields used here are read; their
// numbers are from onnx.proto.

type field struct {
	number int
	value  uint64 // of a number
	bytes  []byte // of anything longer
}

// fields splits a message. It panics on a damaged one, which Load turns into an
// error.
func fields(message []byte) (all []field) {
	varint := func() uint64 {
		value, size := binary.Uvarint(message)
		if size <= 0 {
			panic("damaged number")
		}
		message = message[size:]
		return value
	}
	take := func(count uint64) []byte {
		if count > uint64(len(message)) {
			panic("cut short")
		}
		taken := message[:count]
		message = message[count:]
		return taken
	}
	for len(message) > 0 {
		key := varint()
		next := field{number: int(key >> 3)}
		switch key & 7 {
		case 0:
			next.value = varint()
		case 1:
			next.bytes = take(8)
		case 2:
			next.bytes = take(varint())
		case 5:
			next.bytes = take(4)
			next.value = uint64(binary.LittleEndian.Uint32(next.bytes))
		default:
			panic("unknown wire type")
		}
		all = append(all, next)
	}
	return all
}

// integers reads a repeated integer field, packed or not.
func integers(list []int, from field) []int {
	if from.bytes == nil {
		return append(list, int(int64(from.value)))
	}
	for rest := from.bytes; len(rest) > 0; {
		value, size := binary.Uvarint(rest)
		if size <= 0 {
			panic("damaged number")
		}
		list, rest = append(list, int(int64(value))), rest[size:]
	}
	return list
}

// constant is an array stored in the file.
type constant struct {
	shape  []int
	floats []float32
	ints   []int
}

func readConstant(message []byte) (name string, read constant) {
	var kind uint64
	var raw []byte
	for _, f := range fields(message) {
		switch f.number {
		case 1:
			read.shape = integers(read.shape, f)
		case 2:
			kind = f.value
		case 4: // float_data
			for rest := f.bytes; len(rest) >= 4; rest = rest[4:] {
				read.floats = append(read.floats, math.Float32frombits(binary.LittleEndian.Uint32(rest)))
			}
		case 7: // int64_data
			read.ints = integers(read.ints, f)
		case 8:
			name = string(f.bytes)
		case 9:
			raw = f.bytes
		}
	}
	switch kind {
	case 1:
		for ; len(raw) >= 4; raw = raw[4:] {
			read.floats = append(read.floats, math.Float32frombits(binary.LittleEndian.Uint32(raw)))
		}
	case 7:
		for ; len(raw) >= 8; raw = raw[8:] {
			read.ints = append(read.ints, int(int64(binary.LittleEndian.Uint64(raw))))
		}
	default:
		panic(fmt.Sprintf("%s holds numbers of type %d", name, kind))
	}
	if count := product(read.shape); count != len(read.floats)+len(read.ints) {
		panic(fmt.Sprintf("%s has %d numbers instead of %d", name, len(read.floats)+len(read.ints), count))
	}
	return name, read
}

// node is one operation.
type node struct {
	op              string
	inputs, outputs []string
	ints            map[string][]int
	floats          map[string]float32
	texts           map[string]string
}

func readNode(message []byte) node {
	read := node{ints: map[string][]int{}, floats: map[string]float32{}, texts: map[string]string{}}
	for _, f := range fields(message) {
		switch f.number {
		case 1:
			read.inputs = append(read.inputs, string(f.bytes))
		case 2:
			read.outputs = append(read.outputs, string(f.bytes))
		case 4:
			read.op = string(f.bytes)
		case 5:
			var name string
			attribute := fields(f.bytes)
			for _, a := range attribute {
				if a.number == 1 {
					name = string(a.bytes)
				}
			}
			for _, a := range attribute {
				switch a.number {
				case 2:
					read.floats[name] = math.Float32frombits(uint32(a.value))
				case 3, 8:
					read.ints[name] = integers(read.ints[name], a)
				case 4:
					read.texts[name] = string(a.bytes)
				}
			}
		}
	}
	return read
}

// numbers is an attribute with a list of integers, or what it is when left out.
func (n node) numbers(name string, usual ...int) []int {
	if given, ok := n.ints[name]; ok {
		return given
	}
	return usual
}

type graph struct {
	nodes     []node
	constants map[string]constant
	inputs    map[string][]int
	outputs   []string
}

func readGraph(file []byte) graph {
	read := graph{constants: map[string]constant{}, inputs: map[string][]int{}}
	for _, top := range fields(file) {
		if top.number != 7 {
			continue
		}
		for _, f := range fields(top.bytes) {
			switch f.number {
			case 1:
				read.nodes = append(read.nodes, readNode(f.bytes))
			case 5:
				name, value := readConstant(f.bytes)
				read.constants[name] = value
			case 11:
				name, shape := readShape(f.bytes)
				read.inputs[name] = shape
			case 12:
				name, _ := readShape(f.bytes)
				read.outputs = append(read.outputs, name)
			}
		}
	}
	return read
}

// readShape reads a ValueInfoProto: its name, and type.tensor_type.shape.dim.
func readShape(message []byte) (name string, shape []int) {
	for _, f := range fields(message) {
		switch f.number {
		case 1:
			name = string(f.bytes)
		case 2:
			for _, kind := range fields(f.bytes) {
				for _, tensor := range fields(kind.bytes) {
					if tensor.number != 2 {
						continue
					}
					for _, dimension := range fields(tensor.bytes) {
						for _, size := range fields(dimension.bytes) {
							shape = append(shape, int(size.value))
						}
					}
				}
			}
		}
	}
	return name, shape
}

func product(shape []int) int {
	count := 1
	for _, size := range shape {
		count *= size
	}
	return count
}
