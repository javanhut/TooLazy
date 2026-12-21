package nn

// Nearly all the time goes into the two loops here.

// table is a matrix of weights laid out for multiply: for every four results,
// the four weights of each input in turn.
type table struct {
	inputs, results int
	weights         []float32
	bias            []float32 // a multiple of four long
}

func pack(inputs, results int, weight func(to, from int) float32, bias []float32) table {
	fours := (results + 3) / 4
	packed := table{inputs, results, make([]float32, fours*4*inputs), make([]float32, fours*4)}
	copy(packed.bias, bias)
	for to := range results {
		for from := range inputs {
			packed.weights[(to/4*inputs+from)*4+to%4] = weight(to, from)
		}
	}
	return packed
}

// multiply works out rows×results numbers from rows×inputs. Four rows and four
// results at a time keep all sums in registers.
func (t table) multiply(out, in []float32, rows int) {
	n, results := t.inputs, t.results
	row := 0
	for ; row+4 <= rows; row += 4 {
		a := in[row*n:][:n]
		b := in[(row+1)*n:][:n]
		c := in[(row+2)*n:][:n]
		d := in[(row+3)*n:][:n]
		for first := 0; first < results; first += 4 {
			weights := t.weights[first*n:][:4*n]
			bias := (*[4]float32)(t.bias[first:])
			a0, a1, a2, a3 := bias[0], bias[1], bias[2], bias[3]
			b0, b1, b2, b3 := a0, a1, a2, a3
			c0, c1, c2, c3 := a0, a1, a2, a3
			d0, d1, d2, d3 := a0, a1, a2, a3
			for i := range a {
				w := (*[4]float32)(weights)
				weights = weights[4:]
				x, y, z, v := a[i], b[i], c[i], d[i]
				a0 += x * w[0]
				a1 += x * w[1]
				a2 += x * w[2]
				a3 += x * w[3]
				b0 += y * w[0]
				b1 += y * w[1]
				b2 += y * w[2]
				b3 += y * w[3]
				c0 += z * w[0]
				c1 += z * w[1]
				c2 += z * w[2]
				c3 += z * w[3]
				d0 += v * w[0]
				d1 += v * w[1]
				d2 += v * w[2]
				d3 += v * w[3]
			}
			last := min(first+4, results)
			copy(out[row*results+first:row*results+last], []float32{a0, a1, a2, a3})
			copy(out[(row+1)*results+first:(row+1)*results+last], []float32{b0, b1, b2, b3})
			copy(out[(row+2)*results+first:(row+2)*results+last], []float32{c0, c1, c2, c3})
			copy(out[(row+3)*results+first:(row+3)*results+last], []float32{d0, d1, d2, d3})
		}
	}
	for ; row < rows; row++ {
		a := in[row*n:][:n]
		for first := 0; first < results; first += 4 {
			weights := t.weights[first*n:][:4*n]
			bias := (*[4]float32)(t.bias[first:])
			a0, a1, a2, a3 := bias[0], bias[1], bias[2], bias[3]
			for _, x := range a {
				w := (*[4]float32)(weights)
				weights = weights[4:]
				a0 += x * w[0]
				a1 += x * w[1]
				a2 += x * w[2]
				a3 += x * w[3]
			}
			copy(out[row*results+first:row*results+min(first+4, results)], []float32{a0, a1, a2, a3})
		}
	}
}

// accumulate adds to each channel's sum a row of pixels, times their weights.
func accumulate(sum, row []float32, weights [][]float32) {
	n := len(sum)
	for ; len(weights) >= 5; weights = weights[5:] {
		a, b, c, d, e := row[:n], row[n:][:n], row[2*n:][:n], row[3*n:][:n], row[4*n:][:n]
		p, q, r, s, t := weights[0][:n], weights[1][:n], weights[2][:n], weights[3][:n], weights[4][:n]
		for i := range sum {
			sum[i] += a[i]*p[i] + b[i]*q[i] + c[i]*r[i] + d[i]*s[i] + e[i]*t[i]
		}
		row = row[5*n:]
	}
	for ; len(weights) >= 3; weights = weights[3:] {
		a, b, c := row[:n], row[n:][:n], row[2*n:][:n]
		p, q, r := weights[0][:n], weights[1][:n], weights[2][:n]
		for i := range sum {
			sum[i] += a[i]*p[i] + b[i]*q[i] + c[i]*r[i]
		}
		row = row[3*n:]
	}
	for _, weight := range weights {
		a, w := row[:n], weight[:n]
		for i := range sum {
			sum[i] += a[i] * w[i]
		}
		if len(row) > n {
			row = row[n:]
		}
	}
}
