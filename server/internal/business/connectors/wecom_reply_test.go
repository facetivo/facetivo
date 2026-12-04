package connectors

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestWeComReplyRefreshesAndFinishesOneStream(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	type frame struct {
		text   string
		finish bool
	}
	received := make(chan frame, 4)
	expect := func(want frame) {
		t.Helper()
		select {
		case got := <-received:
			if got != want {
				t.Errorf("reply frame = %+v, want %+v", got, want)
			}
		case <-ctx.Done():
			t.Error("reply frame did not arrive while the turn was open")
		}
	}
	runErr, replyErr := StreamWeComReply(ctx, func(_ context.Context, text string, finish bool) error {
		received <- frame{text, finish}
		return nil
	}, func(start func(), appendText func(string)) (string, string, error) {
		start()
		expect(frame{"正在处理…", false})
		appendText("第一段")
		appendText("，第二段")
		expect(frame{"第一段，第二段", false})
		return "第一段，第二段，结束", "", nil
	})
	if runErr != nil || replyErr != nil {
		t.Fatalf("stream failed: %v %v", runErr, replyErr)
	}
	expect(frame{"第一段，第二段，结束", true})
}

func TestWeComReplyDoesNotReplayAfterUnconfirmedUpdate(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	deliveryErr := errors.New("no acknowledgement")
	received := make(chan bool, 4)
	runErr, replyErr := StreamWeComReply(ctx, func(_ context.Context, _ string, finish bool) error {
		received <- finish
		return deliveryErr
	}, func(start func(), _ func(string)) (string, string, error) {
		start()
		select {
		case finish := <-received:
			if finish {
				t.Error("first response already finished")
			}
		case <-ctx.Done():
			t.Error("initial reply did not arrive")
		}
		return "Complete answer", "", nil
	})
	if runErr != nil || !errors.Is(replyErr, deliveryErr) || len(received) != 0 {
		t.Fatalf("delivery failure replayed or failed the turn: %v %v", runErr, replyErr)
	}
}
