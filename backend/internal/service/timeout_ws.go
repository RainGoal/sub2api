package service

import (
	"context"
	"time"

	coderws "github.com/coder/websocket"
)

// Queue only verified, bounded prelude frames. The protocol-specific reader
// receives those frames in order as soon as replay becomes unsafe.
func (a *timeoutAttempt) writeWS(ctx context.Context, lease *openAIWSConnLease, payload any, timeout time.Duration) error {
	if a != nil {
		if err := a.start(); err != nil {
			return err
		}
		a.outputSeen = false
		a.frames = nil
		timeout = min(timeout, time.Until(a.deadline))
	}
	err := lease.WriteJSONWithContextTimeout(ctx, payload, timeout)
	if err != nil && a != nil && !time.Now().Before(a.deadline) {
		return a.expired("websocket_write", false)
	}
	return err
}

func (a *timeoutAttempt) readWS(ctx context.Context, lease *openAIWSConnLease, timeout time.Duration, replay bool) ([]byte, error) {
	if a == nil {
		return lease.ReadMessageWithContextTimeout(ctx, timeout)
	}
	size := 0
	for !a.outputSeen {
		remaining := time.Until(a.deadline)
		if remaining <= 0 {
			return nil, a.expired("websocket_first_semantic_output", replay)
		}
		frame, err := lease.ReadMessageWithContextTimeout(ctx, remaining)
		if err != nil {
			if !time.Now().Before(a.deadline) {
				return nil, a.expired("websocket_first_semantic_output", replay)
			}
			return nil, err
		}
		a.frames = append(a.frames, frame)
		size += len(frame)
		a.outputSeen = size >= openAIBlankStreamMaxBytes || len(a.frames) >= 1024 || !timeoutPrelude("", frame)
	}
	if len(a.frames) == 0 {
		return lease.ReadMessageWithContextTimeout(ctx, timeout)
	}
	frame := a.frames[0]
	a.frames[0] = nil
	a.frames = a.frames[1:]
	return frame, nil
}

type timeoutFrame struct {
	kind coderws.MessageType
	data []byte
}

func (c *openAIWSPassthroughFirstOutputFrameConn) ReadFrame(ctx context.Context) (coderws.MessageType, []byte, error) {
	if c == nil {
		return coderws.MessageText, nil, errOpenAIWSConnClosed
	}
	if len(c.staged) == 0 {
		size := 0
		for {
			kind, data, err := c.readFrame(ctx)
			if err != nil {
				return kind, nil, err
			}
			state := c.deadlineState()
			if len(c.staged) == 0 && state.deadline.attempt == nil {
				return kind, data, nil
			}
			c.staged = append(c.staged, timeoutFrame{kind: kind, data: data})
			size += len(data)
			if !state.armed || state.deadline.attempt == nil || !timeoutPrelude("", data) {
				break
			}
			if size >= openAIBlankStreamMaxBytes || len(c.staged) >= 1024 {
				c.armActiveReadDeadline()
				break
			}
		}
	}
	first := c.staged[0]
	c.staged[0] = timeoutFrame{}
	c.staged = c.staged[1:]
	return first.kind, first.data, nil
}
