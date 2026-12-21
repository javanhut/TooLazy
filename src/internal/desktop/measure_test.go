//go:build darwin

package desktop

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"toolazy/src/internal/session"
)

// TestMeasure prints the numbers compared before and after the speed work.
// TOOLAZY_MEASURE=1 go test -run TestMeasure -v ./src/internal/desktop
func TestMeasure(t *testing.T) {
	if os.Getenv("TOOLAZY_MEASURE") == "" {
		t.Skip("set TOOLAZY_MEASURE=1")
	}
	// 1. A toolbar that Chromium reaches by four paths.
	var buttons []*axFixture
	for _, label := range []string{"Back", "Forward", "Reload", "Address and search bar", "Extensions", "Menu"} {
		buttons = append(buttons, axNode("AXButton", label))
	}
	toolbar := axNode("AXToolbar", "", buttons...)
	window := axNode("AXWindow", "Brave", axNode("AXGroup", "", toolbar), axNode("AXGroup", "", toolbar), axNode("AXGroup", "", toolbar), toolbar)
	ids := map[*axFixture]int{}
	for index, button := range buttons {
		ids[button] = index + 1
	}
	r := elementReader{currentRows: map[int]rowTarget{}, deadline: time.Now().Add(readDeadline)}
	visitElements(&r, func(n *axFixture) int { return ids[n] }, window, window.info.Frame, 0, nil)
	var listed []string
	for _, element := range r.output {
		listed = append(listed, element.String())
	}
	fmt.Printf("MEASURE elements: %d listed for %d controls, %d bytes\n", len(r.output), len(buttons), len(strings.Join(listed, "\n")))

	// 2. see with no arguments, with Screen Recording on.
	fake := newFake()
	d := New(Options{Images: true}, fake, session.New(nil))
	began := time.Now()
	result := CallTool(d, "see", map[string]any{})
	fmt.Printf("MEASURE see: %d bytes of picture, %d of text, %v\n", len(result.JPEG), len(result.Text), time.Since(began).Round(time.Millisecond))

	// 3. A click and the wait a model adds after it. The screen settles at once.
	for _, seconds := range []float64{1, 2, 3} {
		began = time.Now()
		if report, ok := act(t, d, fmt.Sprintf(`[{"do":"click","id":%d},{"do":"wait","seconds":%v}]`, openButton, seconds)); !ok {
			t.Fatal(report)
		}
		fmt.Printf("MEASURE click+wait %vs: %v\n", seconds, time.Since(began).Round(time.Millisecond))
	}
	began = time.Now()
	act(t, d, fmt.Sprintf(`[{"do":"click","id":%d}]`, openButton))
	fmt.Printf("MEASURE click alone: %v\n", time.Since(began).Round(time.Millisecond))
}
