package sshclient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/ssh"
)

const maxCommandOutputBytes = 64 << 10 // 64 KiB

// CommandResult 表示在宿主机上非交互执行单条 Shell 命令的结果。
type CommandResult struct {
	ExitCode  int
	Stdout    string
	Stderr    string
	Truncated bool
}

type limitedBuffer struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.limit <= 0 {
		return l.buf.Write(p)
	}
	remain := l.limit - l.buf.Len()
	if remain <= 0 {
		l.truncated = true
		return len(p), nil
	}
	if len(p) > remain {
		_, _ = l.buf.Write(p[:remain])
		l.truncated = true
		return len(p), nil
	}
	return l.buf.Write(p)
}

// ExecCommand 通过已校验的 SSH 配置在目标节点宿主机执行非交互式 Shell 命令。
func ExecCommand(ctx context.Context, cfg Config, command string) (CommandResult, error) {
	command = strings.TrimSpace(command)
	if command == "" {
		return CommandResult{}, errors.New("执行的命令不能为空")
	}

	client, err := dialClient(ctx, cfg)
	if err != nil {
		return CommandResult{}, err
	}
	defer func() { _ = client.Close() }()

	session, err := client.NewSession()
	if err != nil {
		return CommandResult{}, fmt.Errorf("创建 SSH 会话失败: %w", err)
	}
	defer func() { _ = session.Close() }()

	stdout := &limitedBuffer{limit: maxCommandOutputBytes}
	stderr := &limitedBuffer{limit: maxCommandOutputBytes}
	session.Stdout = stdout
	session.Stderr = stderr

	runErr := runSessionWithContext(ctx, session, command)
	res := CommandResult{
		ExitCode:  0,
		Stdout:    stdout.buf.String(),
		Stderr:    stderr.buf.String(),
		Truncated: stdout.truncated || stderr.truncated,
	}
	if runErr != nil {
		var exitErr *ssh.ExitError
		if errors.As(runErr, &exitErr) {
			res.ExitCode = exitErr.ExitStatus()
			return res, nil
		}
		return res, runErr
	}
	return res, nil
}
