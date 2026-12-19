// Command toolazy lets any AI see and control this Mac.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"toolazy/internal/mac"
)

const usage = `toolazy: let any AI use this Mac.

  toolazy doctor [--request]     Check permissions, and ask macOS for them
  toolazy mcp                    Serve MCP over stdio, for AI apps that support it
  toolazy run --model M [TASK]   Run a task with any OpenAI-compatible model (no TASK: chat)
  toolazy see                    Print what an AI would see right now
  toolazy displays               List the displays, for --display

Options
  --app NAME         Only see and use this app. Repeat for several.
  --no-images        Never send screenshots, for models without vision
  --grid             The model gives positions on a 0-1000 grid (Gemini, Qwen)
  --display N        Use this display. Default: the main one
  --base-url URL     Model server for run. Default: http://localhost:11434/v1 (Ollama)
  --max-turns N      Give up after N model calls. Default: 50
  --voice            With run: say tasks aloud and hear the answers
  --metrics FILE     With run: add a line of JSON about speed and outcome per task

` + "`run` sends the key in TOOLAZY_API_KEY, if set, to the model server."

// command is a parsed command line.
type command struct {
	name     string
	options  Options
	model    string
	baseURL  string
	maxTurns int
	voice    bool
	metrics  string
	request  bool
	task     string
}

func parseCommand(arguments []string) (command, error) {
	parsed := command{name: "help", options: Options{Images: true}, baseURL: "http://localhost:11434/v1", maxTurns: 50}
	if len(arguments) > 0 {
		parsed.name, arguments = arguments[0], arguments[1:]
	}
	var words []string
	for len(arguments) > 0 {
		argument := arguments[0]
		arguments = arguments[1:]
		var value string
		switch argument {
		case "--app", "--model", "--base-url", "--max-turns", "--display", "--metrics":
			if len(arguments) == 0 {
				return parsed, fail("%s needs a value", argument)
			}
			value, arguments = arguments[0], arguments[1:]
		}
		switch argument {
		case "--app":
			parsed.options.Apps = append(parsed.options.Apps, value)
		case "--no-images":
			parsed.options.Images = false
		case "--grid":
			parsed.options.Grid = true
		case "--model":
			parsed.model = value
		case "--base-url":
			address, err := url.Parse(value)
			if err != nil || (address.Scheme != "http" && address.Scheme != "https") || address.Host == "" {
				return parsed, fail("Not a valid URL: %s", value)
			}
			parsed.baseURL = value
		case "--max-turns":
			turns, err := strconv.Atoi(value)
			if err != nil || turns <= 0 {
				return parsed, fail("--max-turns needs a positive number")
			}
			parsed.maxTurns = turns
		case "--display":
			display, err := strconv.Atoi(value)
			if err != nil || display <= 0 {
				return parsed, fail("--display needs a number from 1")
			}
			parsed.options.Display = display
		case "--voice":
			parsed.voice = true
		case "--metrics":
			parsed.metrics = value
		case "--request":
			parsed.request = true
		default:
			if strings.HasPrefix(argument, "--") {
				return parsed, fail("Unknown option %s\n\n%s", argument, usage)
			}
			words = append(words, argument)
		}
	}
	parsed.task = strings.Join(words, " ")

	switch parsed.name {
	case "doctor", "mcp", "see", "displays", "help", "--help", "-h":
	case "run":
		if parsed.model == "" {
			return parsed, fail("run needs --model, e.g. --model gemma4")
		}
	default:
		return parsed, fail("Unknown command %s\n\n%s", parsed.name, usage)
	}
	if parsed.name != "run" && (parsed.voice || parsed.metrics != "") {
		return parsed, fail("--voice and --metrics only work with run")
	}
	return parsed, nil
}

// AppKit only works on the thread the process started with, so keep main there.
func init() { runtime.LockOSThread() }

func main() {
	parsed, err := parseCommand(os.Args[1:])
	if err != nil {
		logf("%v", err)
		os.Exit(1)
	}
	switch parsed.name {
	case "help", "--help", "-h":
		fmt.Println(usage)
		return
	case "doctor":
		os.Exit(doctor(parsed.request))
	case "displays":
		for index, display := range mac.Displays() {
			fmt.Println(describeDisplay(index+1, display))
		}
		return
	}

	mac.Prepare()
	loadLayout()
	// AppKit owns the main thread for the overlay and approval prompts; the AI
	// side runs beside it.
	go func() { os.Exit(serve(parsed)) }()
	// However we're ended, don't leave a button or key held down.
	ended := make(chan os.Signal, 1)
	signal.Notify(ended, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		<-ended
		mac.ReleaseInputs()
		os.Exit(130)
	}()
	mac.Run()
}

func describeDisplay(number int, display mac.Display) string {
	text := fmt.Sprintf("%d: %.0fx%.0f points at %.0f,%.0f, %gx", number,
		display.Bounds.W, display.Bounds.H, display.Bounds.X, display.Bounds.Y, display.Scale)
	if display.Main {
		text += " (main)"
	}
	return text
}

// doctor reports on permissions and returns the exit code.
func doctor(request bool) int {
	if request {
		mac.RequestPermissions()
	}
	state := func(granted bool) string {
		if granted {
			return "granted"
		}
		return "MISSING"
	}
	accessibility, recording := mac.CanUseAccessibility(), mac.CanRecordScreen()
	fmt.Println("Accessibility (read the interface, click, type): " + state(accessibility))
	fmt.Println("Screen Recording (see the screen):               " + state(recording))
	if accessibility && recording {
		return 0
	}
	fmt.Println(`
macOS gives these to the app that starts toolazy, such as your terminal or AI app.
Turn it on in System Settings > Privacy & Security, under both headings, then restart that app.`)
	if !request {
		fmt.Println("Run `toolazy doctor --request` to have macOS ask.")
	}
	return 1
}

// serve does what was asked and returns the exit code.
func serve(parsed command) int {
	session := newSession(nil)
	if parsed.name == "mcp" || parsed.name == "run" {
		mac.ShowStatus(parsed.name == "run")
		session = newSession(mac.SetStatus)
		session.Doing(idle)
		go session.obey(func() {
			if parsed.name == "mcp" {
				mac.StopUser() // there's no task of ours to end, so the next step has to ask
			}
		})
	}
	desktop := newDesktop(parsed.options, &macHost{}, session)
	call := func(name string, arguments map[string]any) ToolResult { return callTool(desktop, name, arguments) }

	switch parsed.name {
	case "see":
		result := call("see", map[string]any{"image": false})
		fmt.Println(result.Text)
		if result.IsError {
			return 1
		}
	case "mcp":
		MCPServer{Call: call}.Run(os.Stdin, os.Stdout)
	case "run":
		agent := NewAgent(parsed.baseURL, parsed.model, os.Getenv("TOOLAZY_API_KEY"), parsed.maxTurns, call)
		agent.gate, agent.notes = session.Wait, session.Notes
		say := func(string) {}
		if parsed.voice {
			voice, err := startVoice(session)
			if err != nil {
				logf("Couldn't start listening: %v.", err)
				return 1
			}
			say = voice.say
		}
		if parsed.task != "" {
			session.Add(parsed.task)
		}
		if parsed.task != "" && !parsed.voice {
			session.Close() // only this, and what's added from the menu bar meanwhile
		} else {
			go readTasks(session, os.Stdin, !parsed.voice)
		}
		if err := work(agent, session, parsed.metrics, say); err != nil {
			logf("%v", err)
			return 1
		}
	}
	return 0
}

const chatHelp = `Type a task, and more while it works: they wait their turn. Also:
  /now TEXT   tell the AI something about the task it's working on
  /queue      list the waiting tasks      /clear   forget them
  /pause      /resume      /stop`

// readTasks takes tasks and commands from the keyboard until the input ends.
// With last, no more tasks can come after that.
func readTasks(session *Session, in io.Reader, last bool) {
	if last {
		defer session.Close()
	}
	logf("%s", chatHelp)
	reader := bufio.NewReader(in)
	for {
		line, err := reader.ReadString('\n')
		if line = strings.TrimSpace(line); line != "" {
			if reply := chatLine(session, line); reply != "" {
				logf("%s", reply)
			}
		}
		if err != nil {
			return
		}
	}
}

// chatLine handles one typed line and returns what to tell the person.
func chatLine(session *Session, line string) string {
	word, rest, _ := strings.Cut(line, " ")
	switch word {
	case "/now":
		session.Say(rest)
	case "/pause":
		session.Pause()
		return "Paused. /resume to go on."
	case "/resume":
		session.Resume()
	case "/stop":
		session.Stop()
	case "/clear":
		return fmt.Sprintf("Forgot %d task(s).", session.Clear())
	case "/queue":
		waiting := session.Waiting()
		for index := range waiting {
			waiting[index] = fmt.Sprintf("%d. %s", index+1, waiting[index])
		}
		return orElse(strings.Join(waiting, "\n"), "Nothing is waiting.")
	default:
		if strings.HasPrefix(word, "/") {
			return chatHelp
		}
		session.Add(line)
	}
	return ""
}

// work runs tasks until there are none left and none will come. It returns the
// last task's error.
func work(agent *Agent, session *Session, metrics string, say func(string)) error {
	var failed error
	for {
		ctx, task, ok := session.Next()
		if !ok {
			return failed
		}
		var text string
		text, failed = agent.Run(ctx, task)
		session.Done()
		if failed != nil {
			text = failed.Error()
			logf("%s", text)
		} else {
			fmt.Println(text)
		}
		say(text)
		logf("(%s)", agent.Last)
		if err := appendMetrics(metrics, agent.Last); err != nil {
			logf("Couldn't write %s: %v", metrics, err)
		}
	}
}

// appendMetrics adds a line about a task to a file, if there is one.
func appendMetrics(path string, metrics Metrics) error {
	if path == "" {
		return nil
	}
	line, err := encode(struct {
		Time string `json:"time"`
		Metrics
	}{time.Now().UTC().Format(time.RFC3339), metrics})
	if err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = file.Write(append(line, '\n'))
	return errors.Join(err, file.Close())
}
