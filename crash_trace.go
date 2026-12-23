package main

import (
	"fmt"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// Turning what Go prints about a crash into a report.
//
// A trace is full of things that must not leave this machine. The text of a
// panic can hold anything at all - a file name, usually - and every call is
// printed with its arguments. So nothing is copied across as it stands: the
// text only counts if it is one of Go's own fixed sentences, and a call is
// reduced to the function, the source file and the line, all three of which
// are the same on every machine this build runs on.

// knownPanics are the sentences Go itself uses. Several go on to say which
// index or which type; the report stops where the fixed part does.
var knownPanics = []string{
	"runtime error: invalid memory address or nil pointer dereference",
	"runtime error: index out of range",
	"runtime error: slice bounds out of range",
	"runtime error: integer divide by zero",
	"runtime error: makeslice: len out of range",
	"runtime error: makeslice: cap out of range",
	"runtime error: hash of unhashable type",
	"runtime error: comparing uncomparable type",
	"interface conversion",
	"assignment to entry in nil map",
	"close of closed channel",
	"close of nil channel",
	"send on closed channel",
	"concurrent map writes",
	"concurrent map read and map write",
	"concurrent map iteration and map write",
	"all goroutines are asleep - deadlock!",
	"stack overflow",
	"out of memory",
	"runtime: out of memory",
	"unexpected signal during runtime execution",
	"sync: negative WaitGroup counter",
	"sync: unlock of unlocked mutex",
	"sync: Unlock of unlocked RWMutex",
	"sync: RUnlock of unlocked RWMutex",
}

func fixedMessage(text string) string {
	for _, known := range knownPanics {
		if strings.HasPrefix(text, known) {
			return known
		}
	}
	return ""
}

// panicMessage is the same for a value caught by recover.
func panicMessage(v any) string {
	switch v := v.(type) {
	case error:
		return fixedMessage(v.Error())
	case string:
		return fixedMessage(v)
	}
	return ""
}

var (
	traceException = regexp.MustCompile(`^Exception (0x[0-9a-f]+) `)
	tracePC        = regexp.MustCompile(`^PC=0x([0-9a-f]+)`)
	traceGoroutine = regexp.MustCompile(`^goroutine \d+ .*\[`)
	traceLocation  = regexp.MustCompile(`^\t(.+):(\d+)(?: \+0x[0-9a-f]+)?(?: fp=.*)?$`)
	traceFunction  = regexp.MustCompile(`^[\pL\pN_./*()\[\]·,~-]+$`)
	modulePin      = regexp.MustCompile(`@[^/]+`)
)

// readCrashTrace fills in the parts of a report a trace can tell: what
// happened, and where.
func readCrashTrace(text string, modules []crashDLL) crashReport {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	r := crashReport{Kind: "go", What: "fatal error"}

	start := len(lines)
	var at []crashFrame
head:
	for i, line := range lines {
		switch {
		case strings.HasPrefix(line, "panic: "):
			// The first is the one that began it; any after it are the same
			// one passed on, or trouble met on the way out.
			if r.What != "panic" {
				r.What, r.Message = "panic", fixedMessage(strings.TrimPrefix(line, "panic: "))
			}
		case strings.HasPrefix(line, "fatal error: "):
			r.Message = fixedMessage(strings.TrimPrefix(line, "fatal error: "))
		case traceException.MatchString(line):
			// Windows stopped the program, inside code that is not Go's: a
			// DLL. The calls that led into it follow with no heading.
			r.Kind, r.What = "native", traceException.FindStringSubmatch(line)[1]
		case r.Kind == "native" && tracePC.MatchString(line):
			pc, _ := strconv.ParseUint(tracePC.FindStringSubmatch(line)[1], 16, 64)
			at = moduleFrame(pc, modules)
			start = i + 1
			break head
		case traceGoroutine.MatchString(line):
			start = i + 1
			break head
		}
	}

	var frames []crashFrame
	for i := start; i+1 < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "" {
			if len(frames) > 0 {
				break
			}
			continue
		}
		if strings.HasPrefix(lines[i], "created by ") {
			break
		}
		m := traceLocation.FindStringSubmatch(lines[i+1])
		if m == nil || strings.HasPrefix(lines[i], "\t") {
			continue
		}
		name := lines[i]
		if cut := strings.LastIndex(name, "("); cut > 0 {
			name = name[:cut]
		}
		n, _ := strconv.Atoi(m[2])
		frames = append(frames, goFrame(name, m[1], n))
		i++
	}
	r.Frames = append(at, fromThePanic(frames)...)
	if len(r.Frames) > crashMaxFrames {
		r.Frames = r.Frames[:crashMaxFrames]
	}
	return r
}

// moduleFrame places an address in the DLL that was loaded there.
func moduleFrame(pc uint64, modules []crashDLL) []crashFrame {
	for _, m := range modules {
		if pc > m.Base && pc-m.Base < m.Size {
			return []crashFrame{{Module: m.Name, Offset: pc - m.Base}}
		}
	}
	return nil
}

// panicFrames is the stack of the panic being recovered from, for use directly
// in the deferred function that recovered it.
func panicFrames() []crashFrame {
	pc := make([]uintptr, 128)
	calls := runtime.CallersFrames(pc[:runtime.Callers(2, pc)])
	var frames []crashFrame
	for {
		c, more := calls.Next()
		if c.Function != "" && c.Function != "runtime.goexit" {
			frames = append(frames, goFrame(c.Function, c.File, c.Line))
		}
		if !more {
			break
		}
	}
	return fromThePanic(frames)
}

// fromThePanic drops the top of a stack down to the code that failed, which is
// under Go's own panic handling and anything that caught it and threw it again.
func fromThePanic(frames []crashFrame) []crashFrame {
	for i := len(frames) - 1; i >= 0; i-- {
		if f := frames[i].Function; f == "panic" || f == "runtime.gopanic" {
			frames = frames[i+1:]
			break
		}
	}
	for i, f := range frames {
		if !strings.HasPrefix(f.File, "lib/runtime/") && !strings.HasPrefix(f.File, "lib/internal/runtime/") &&
			!strings.HasPrefix(f.Function, "runtime.") {
			return frames[i:]
		}
	}
	return frames
}

// goFrame names one call. Release builds are made with -trimpath, so a source
// file is known by its module and never by the folder it was compiled in.
func goFrame(function, file string, line int) crashFrame {
	f := crashFrame{Function: function}
	if !traceFunction.MatchString(function) {
		f.Function = "unknown"
	}
	file = strings.ReplaceAll(file, `\`, "/")
	if strings.HasPrefix(file, "/") || strings.ContainsAny(file, ":<") || !strings.HasSuffix(file, ".go") && !strings.HasSuffix(file, ".s") {
		return f // compiled without -trimpath, or generated and so not a file
	}
	if !strings.HasPrefix(file, crashModule) {
		file = "lib/" + modulePin.ReplaceAllString(file, "")
	}
	f.File, f.Line = file, line
	return f
}

// describe is for the log and the tests.
func (f crashFrame) String() string {
	if f.Module != "" {
		return fmt.Sprintf("%s+%#x", f.Module, f.Offset)
	}
	return fmt.Sprintf("%s %s:%d", f.Function, f.File, f.Line)
}
