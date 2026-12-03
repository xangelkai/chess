package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type engine struct {
	path    string
	backend string
}

func (e engine) move(ctx context.Context, weights string, moves []string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, e.path, "--weights="+weights, "--backend="+e.backend)
	cmd.Dir = filepath.Dir(e.path)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return "", err
	}
	defer stdin.Close()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	defer func() {
		cancel()
		_ = cmd.Wait()
	}()

	lines := bufio.NewScanner(stdout)
	send := func(command string) error {
		_, err := fmt.Fprintln(stdin, command)
		return err
	}
	read := func(prefix string) (string, error) {
		for lines.Scan() {
			if strings.HasPrefix(lines.Text(), prefix) {
				return lines.Text(), nil
			}
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if err := lines.Err(); err != nil {
			return "", err
		}
		return "", fmt.Errorf("Lc0 exited before returning %s", strings.TrimSpace(prefix))
	}
	for _, step := range []struct{ command, reply string }{
		{"uci", "uciok"},
		{"isready", "readyok"},
	} {
		if err := send(step.command); err != nil {
			return "", err
		}
		if _, err := read(step.reply); err != nil {
			return "", err
		}
	}
	position := "position startpos"
	if len(moves) > 0 {
		position += " moves " + strings.Join(moves, " ")
	}
	if err := send(position); err != nil {
		return "", err
	}
	if err := send("go nodes 1"); err != nil {
		return "", err
	}
	reply, err := read("bestmove ")
	if err != nil {
		return "", err
	}
	fields := strings.Fields(reply)
	if len(fields) < 2 {
		return "", io.ErrUnexpectedEOF
	}
	return fields[1], nil
}
