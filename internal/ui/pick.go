package ui

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

func Raw(keepSignals bool) (restore func(), err error) {
	fd := int(os.Stdin.Fd())
	old, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return nil, err
	}
	raw := *old
	raw.Iflag &^= unix.IXON
	raw.Lflag &^= unix.ECHO | unix.ICANON
	raw.Cc[unix.VSUSP], raw.Cc[unix.VQUIT] = 0, 0
	raw.Cc[unix.VMIN], raw.Cc[unix.VTIME] = 1, 0
	if !keepSignals {
		raw.Lflag &^= unix.ISIG
	}
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, &raw); err != nil {
		return nil, err
	}
	return func() { unix.IoctlSetTermios(fd, unix.TCSETSF, old) }, nil
}

func Pick(title string, options []string) (int, bool) {
	restore, err := Raw(false)
	if err != nil {
		return 0, false
	}
	defer restore()
	fmt.Print("\x1b[?25l")
	defer fmt.Print("\x1b[?25h")

	fmt.Printf("  %s %s\n", title, Dim("↑ ↓ Enter, Esc to leave"))
	chosen := 0
	input := make([]byte, 16)
	for {
		for i, option := range options {
			if i == chosen {
				fmt.Printf("\x1b[2K  %s %s\n", Accent("›"), Bold(option))
			} else {
				fmt.Printf("\x1b[2K    %s\n", option)
			}
		}
		n, err := os.Stdin.Read(input)
		if err != nil {
			return 0, false
		}
		switch string(input[:n]) {
		case "\x1b[A", "\x1bOA", "k":
			chosen = (chosen + len(options) - 1) % len(options)
		case "\x1b[B", "\x1bOB", "j":
			chosen = (chosen + 1) % len(options)
		case "\r", "\n":
			return chosen, true
		case "\x1b", "\x03", "\x04", "q":
			return 0, false
		}
		fmt.Printf("\x1b[%dA", len(options))
	}
}

func Confirm(question string) bool {
	if !In {
		return false
	}
	fmt.Printf("  %s %s ", question, Dim("[y/N]"))
	answer, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		fmt.Println()
		return false
	}
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "y" || answer == "yes"
}
