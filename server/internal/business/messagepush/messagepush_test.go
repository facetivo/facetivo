package messagepush

import (
	"context"
	"testing"
)

func TestPushNeedsAnIdentity(t *testing.T) {
	s := &Service{}
	for _, in := range []PushInput{
		{ConnectorID: "c", Content: "x"},
		{ID: "id", Content: "x"},
		{ID: "id", ConnectorID: "c"},
	} {
		if err := s.Push(context.Background(), in); err == nil {
			t.Errorf("Push(%+v) accepted", in)
		}
	}
}
