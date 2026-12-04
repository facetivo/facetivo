package connectors

import (
	"context"
	"strings"
	"sync"
	"time"
)

const (
	wecomReplyOpenDelay = 750 * time.Millisecond
	wecomReplyInterval  = 2 * time.Second
)

// StreamWeComReply coalesces model text into full-message refreshes. The update and
// final frames share a callback request ID and wait for acknowledgement in order.
func StreamWeComReply(ctx context.Context, reply Reply, run func(start func(), appendText func(string)) (string, string, error)) (runErr, replyErr error) {
	var mu sync.Mutex
	var text string
	doneRunning := make(chan struct{})
	done := make(chan struct{})
	var started bool
	var sent string
	start := func() {
		started = true
		go func() {
			defer close(done)
			timer := time.NewTimer(wecomReplyOpenDelay)
			defer timer.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-doneRunning:
					return
				case <-timer.C:
				}
				mu.Lock()
				content := text
				mu.Unlock()
				if strings.TrimSpace(content) == "" {
					content = "正在处理…"
				}
				content = limitWecomReply(content)
				if content != sent {
					replyErr = reply(ctx, content, false)
					if replyErr != nil {
						return
					}
					sent = content
				}
				timer.Reset(wecomReplyInterval)
			}
		}()
	}
	appendText := func(delta string) {
		mu.Lock()
		defer mu.Unlock()
		if len(text) <= maxWecomSocketMessageBytes {
			text += delta
		}
	}
	final, incomplete, runErr := run(start, appendText)
	close(doneRunning)
	if started {
		<-done
	}
	if replyErr == nil && ctx.Err() == nil {
		if final == "" && sent != "" {
			final = incomplete
		}
		if final != "" {
			replyErr = reply(ctx, final, true)
		}
	}
	return runErr, replyErr
}
