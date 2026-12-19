package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Agent works on tasks with a model: it passes on what the person says, runs the
// tools the model asks for, and tells it what came of them.
type Agent struct {
	chat     provider
	model    string
	maxTurns int
	call     ToolCaller

	// session is how the person steers. It may be nil.
	session *Session
	// speaker gets everything the model says, as it says it. It may be nil.
	speaker speaker

	// requests counts requests to the model server, retries included.
	requests *int
	// Last is how the latest task went.
	Last Metrics
}

// speaker passes the model's words on to the person while they arrive.
type speaker interface {
	// Begin starts a new reply, Hear adds to it, and End says it's complete.
	Begin()
	Hear(text string)
	End()
	// Reached is how much of this reply the person has got so far.
	Reached() string
}

// Metrics is what a task took. It holds nothing about the task itself. Finished
// means the model said so, not that anyone checked.
type Metrics struct {
	Model        string  `json:"model"`
	Outcome      string  `json:"outcome"` // finished, stopped, turn limit or error
	Seconds      float64 `json:"seconds"`
	ModelSeconds float64 `json:"model_seconds"`
	ToolSeconds  float64 `json:"tool_seconds"`
	// How long after the task was given the first words arrived, and the first tool
	// started. 0 if that never happened.
	FirstWords   float64 `json:"first_words_seconds"`
	FirstAction  float64 `json:"first_action_seconds"`
	ModelCalls   int     `json:"model_calls"`
	Interrupted  int     `json:"interrupted"` // replies cut off because the person spoke
	ToolCalls    int     `json:"tool_calls"`
	ToolFailures int     `json:"tool_failures"`
}

func (m Metrics) String() string {
	text := fmt.Sprintf("%s in %.1fs: %d model calls took %.1fs, %d tool calls took %.1fs, %d of them failed",
		m.Outcome, m.Seconds, m.ModelCalls, m.ModelSeconds, m.ToolCalls, m.ToolSeconds, m.ToolFailures)
	if m.FirstWords > 0 {
		text += fmt.Sprintf("; first words after %.1fs", m.FirstWords)
	}
	if m.FirstAction > 0 {
		text += fmt.Sprintf("; first action after %.1fs", m.FirstAction)
	}
	return text
}

var (
	// errStopped ends a task the person stopped.
	errStopped = fail("Stopped.")
	errTurns   = errors.New("too many turns")
	// errCut ends a reply because the person said something.
	errCut = errors.New("interrupted")
)

// newAgent builds an agent for a conversation. requests is the count its provider
// keeps.
func newAgent(chat provider, model string, requests *int, maxTurns int, call ToolCaller) *Agent {
	return &Agent{chat: chat, model: model, requests: requests, maxTurns: maxTurns, call: call}
}

// Run works on one task until the model stops calling tools, or ctx ends.
func (a *Agent) Run(ctx context.Context, task string) (string, error) {
	began := time.Now()
	before := *a.requests
	a.Last = Metrics{Model: a.model, Outcome: "finished"}
	text, err := a.work(ctx, task, began)
	a.Last.Seconds = time.Since(began).Seconds()
	a.Last.ModelCalls = *a.requests - before
	switch {
	case ctx.Err() != nil:
		a.Last.Outcome, err = "stopped", errStopped
	case errors.Is(err, errTurns):
		a.Last.Outcome = "turn limit"
		err = fail("Stopped after %d turns without finishing. Raise --max-turns to allow more.", a.maxTurns)
	case err != nil:
		a.Last.Outcome = "error"
	}
	return text, err
}

func (a *Agent) work(ctx context.Context, task string, began time.Time) (string, error) {
	a.chat.Say(task)
	for range a.maxTurns {
		if a.session != nil {
			if err := a.session.Wait(ctx); err != nil {
				return "", err
			}
			for _, note := range a.session.Notes() {
				a.chat.Say(note)
			}
		}
		asked := time.Now()
		reply, err := a.reply(ctx, began)
		a.Last.ModelSeconds += time.Since(asked).Seconds()
		if errors.Is(err, errCut) {
			a.Last.Interrupted++
			continue
		}
		if err != nil {
			return "", err
		}
		if len(reply.Calls) == 0 {
			return reply.Text, nil
		}
		results := make([]ToolResult, 0, len(reply.Calls))
		for _, call := range reply.Calls {
			if a.Last.FirstAction == 0 {
				a.Last.FirstAction = time.Since(began).Seconds()
			}
			results = append(results, a.run(ctx, call))
		}
		a.chat.Answer(results)
	}
	return "", errTurns
}

// reply gets the model's next turn. If the person says something meanwhile, the
// rest of it isn't worth waiting for.
func (a *Agent) reply(ctx context.Context, began time.Time) (turn, error) {
	asking, cut := context.WithCancel(ctx)
	defer cut()
	if a.session != nil {
		defer a.session.Interruptible(cut)()
	}
	if a.speaker != nil {
		a.speaker.Begin()
	}
	var arrived strings.Builder
	reply, err := a.chat.Reply(asking, func(text string) {
		if strings.TrimSpace(text) != "" && a.Last.FirstWords == 0 {
			a.Last.FirstWords = time.Since(began).Seconds()
		}
		arrived.WriteString(text)
		if a.speaker != nil {
			a.speaker.Hear(text)
		}
	})
	if err == nil {
		if a.speaker != nil {
			a.speaker.End()
		}
		return reply, nil
	}
	if ctx.Err() == nil && asking.Err() != nil {
		said := arrived.String()
		if a.speaker != nil {
			said = a.speaker.Reached()
		}
		a.chat.Cut(said)
		return turn{}, errCut
	}
	return turn{}, err
}

// run does one tool call. Every call needs an answer, even if nothing was done, or
// the next task can't go on from here.
func (a *Agent) run(ctx context.Context, call toolCall) (result ToolResult) {
	a.Last.ToolCalls++
	arguments, ok := parseArguments(call.Arguments)
	switch {
	case ctx.Err() != nil:
		result = ToolResult{Text: "The user stopped this task. Nothing was run.", IsError: true}
	case !ok:
		result = ToolResult{Text: "The arguments were not valid JSON. Nothing was run.", IsError: true}
	case !isTool(call.Name):
		result = ToolResult{Text: "There is no tool named " + clipped(call.Name, 80) + ". Nothing was run.", IsError: true}
	default:
		shown := ""
		if data, err := encode(arguments); err == nil {
			shown = clipped(string(data), 300)
		}
		logf("→ %s %s", call.Name, shown)
		began := time.Now()
		result = a.call(call.Name, arguments)
		a.Last.ToolSeconds += time.Since(began).Seconds()
	}
	if result.IsError {
		a.Last.ToolFailures++
		logf("  %s", clipped(beforeNewline(result.Text), 300))
	}
	return result
}
