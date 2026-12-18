package tool

import (
	"context"
	"encoding/json"
	"testing"
)

type stubRetriever struct {
	got   json.RawMessage
	isErr bool
}

func (s *stubRetriever) Retrieve(_ context.Context, args json.RawMessage) (string, bool) {
	s.got = args
	return `{"status":"invalid_plan"}`, s.isErr
}

func TestSeekTool(t *testing.T) {
	if NewSeek(nil).Offered() {
		t.Fatal("offered without a retriever")
	}
	res, err := NewSeek(nil).Run(context.Background(), Call{Input: []byte(`{}`)})
	if err != nil || !res.IsError {
		t.Fatalf("nil retriever: %+v %v", res, err)
	}
	r := &stubRetriever{isErr: true}
	s := NewSeek(r)
	if !s.Offered() || s.Name() != "seek" || s.InputSchema().Required[0] != "plan" {
		t.Fatal("seek tool shape")
	}
	res, err = s.Run(context.Background(), Call{Input: []byte(`{"plan":{}}`)})
	if err != nil || !res.IsError || res.Text != `{"status":"invalid_plan"}` || string(r.got) != `{"plan":{}}` {
		t.Fatalf("res = %+v %v", res, err)
	}
}
