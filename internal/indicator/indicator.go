package indicator

import (
	_ "embed"
	"fmt"
	"io"
	"os/exec"
	"time"
)

//go:embed indicator.py
var script string

type Indicator struct {
	process *exec.Cmd
	input   io.WriteCloser
}

func Start() *Indicator {
	process := exec.Command("/usr/bin/python3", "-I", "-c", script)
	input, err := process.StdinPipe()
	if err != nil || process.Start() != nil {
		return nil
	}
	return &Indicator{process: process, input: input}
}

func (i *Indicator) Show(color, text string, duration time.Duration) {
	if i != nil {
		fmt.Fprintf(i.input, "%s\t%s\t%d\n", color, text, duration.Milliseconds())
	}
}

func (i *Indicator) Close() {
	if i != nil {
		i.process.Process.Kill()
		i.process.Wait()
	}
}
