package nn

import (
	"math"
	"os"
	"testing"
)

func load(t testing.TB, name string) *Model {
	t.Helper()
	file, err := os.ReadFile("../models/" + name + ".onnx")
	if err != nil {
		t.Fatal(err)
	}
	model, err := Load(file)
	if err != nil {
		t.Fatal(err)
	}
	return model
}

// TestMatchesReference compares with what ONNX Runtime 1.31.1 gives for the same
// made-up picture: the first number of each output, the one a third of the way in,
// the middle one and the last.
func TestMatchesReference(t *testing.T) {
	for name, want := range map[string][][4]float64{
		"palm": {
			{-2.622931957244873, -1.9654067754745483, -2.8940536975860596, -11.975265502929688},
			{-5.706583499908447, -5.575795650482178, -6.370166301727295, -15.656683921813965},
		},
		"hand": {
			{99.19853973388672, 113.85128021240234, 77.2795181274414, 20.675193786621094},
			{0.03589877486228943, 0.03589877486228943, 0.03589877486228943, 0.03589877486228943},
			{0.12014392018318176, 0.12014392018318176, 0.12014392018318176, 0.12014392018318176},
			{-0.01022278144955635, 0.007994466461241245, -0.015881851315498352, -0.0077552348375320435},
		},
	} {
		model := load(t, name)
		for range 2 { // the second run must not see anything of the first
			input := model.Input()
			for i := range input {
				input[i] = float32((i*7919+(i>>5)*104729)%256) / 255
			}
			got := model.Run()
			if len(got) != len(want) {
				t.Fatalf("%s: %d outputs", name, len(got))
			}
			for k, output := range got {
				for j, at := range []int{0, len(output) / 3, len(output) / 2, len(output) - 1} {
					if math.Abs(float64(output[at])-want[k][j]) > 0.001 {
						t.Errorf("%s output %d at %d: %v, want %v", name, k, at, output[at], want[k][j])
					}
				}
			}
		}
	}
}

// TestRefusesDamaged gives an error, not a crash or a model that's wrong.
func TestRefusesDamaged(t *testing.T) {
	file, err := os.ReadFile("../models/hand.onnx")
	if err != nil {
		t.Fatal(err)
	}
	for name, damaged := range map[string][]byte{
		"cut short": file[:len(file)/2], "something else": []byte("not a model at all"),
	} {
		if _, err := Load(damaged); err == nil {
			t.Errorf("%s: loaded", name)
		}
	}
}

func BenchmarkRun(b *testing.B) {
	for _, name := range []string{"palm", "hand"} {
		model := load(b, name)
		b.Run(name, func(b *testing.B) {
			for range b.N {
				model.Run()
			}
		})
	}
}
