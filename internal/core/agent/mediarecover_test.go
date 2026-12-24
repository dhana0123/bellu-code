package agent_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

func mediaErr() fake.Turn {
	return fake.Turn{Err: provider.NewError(fake.ID, "", 400, provider.KindInvalidRequest, "Too many images in request: at most 2 images")}
}

func imagePrompt(n int) agent.PromptInput {
	in := prompt()
	in.Images = true
	for i := 0; i < n; i++ {
		d, _ := json.Marshal(agent.AttachmentData{
			Name: "p.png", Mime: "image/png", Kind: agent.AttachmentImage,
			Data: base64.StdEncoding.EncodeToString([]byte{byte(i + 1), 2, 3}),
		})
		in.Attachments = append(in.Attachments, session.Part{ID: session.NewPartID(), Ordinal: int64(i + 1), Type: session.PartAttachment, Data: d})
	}
	return in
}

func imageCounts(p *fake.Provider) []int {
	var out []int
	for _, r := range p.Requests() {
		out = append(out, agent.CountMedia(r.Messages))
	}
	return out
}

func TestMediaRecoveryRetriesWithFewerImages(t *testing.T) {
	p := fake.New(mediaErr(), say("done"))
	r, st, _, sid := setup(t, p)
	if _, err := r.Start(context.Background(), imagePrompt(4)); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	got := imageCounts(p)
	if !reflect.DeepEqual(got, []int{4, 2}) {
		t.Fatalf("image counts = %v", got)
	}
	last := p.Requests()[1].Messages
	if !strings.Contains(last[0].Text, "was removed") {
		t.Fatalf("no note in %q", last[0].Text)
	}
	// Stored messages keep all four attachments.
	msgs, _ := st.Messages(context.Background(), sid)
	n := 0
	for _, m := range msgs {
		for _, part := range m.Parts {
			if part.Type == session.PartAttachment {
				n++
			}
		}
	}
	if n != 4 {
		t.Fatalf("stored attachments = %d", n)
	}
}

func TestMediaRecoveryStopsAfterFour(t *testing.T) {
	turns := make([]fake.Turn, 6)
	for i := range turns {
		turns[i] = mediaErr()
	}
	p := fake.New(turns...)
	r, _, _, _ := setup(t, p)
	if _, err := r.Start(context.Background(), imagePrompt(8)); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	if got := imageCounts(p); !reflect.DeepEqual(got, []int{8, 4, 2, 1, 0}) {
		t.Fatalf("image counts = %v", got)
	}
}

func TestShrinkMediaOldestFirstAndPure(t *testing.T) {
	img := func(b byte) provider.Image { return provider.Image{MediaType: "image/png", Data: []byte{b}} }
	msgs := []provider.Message{
		{Role: provider.RoleUser, Text: "a", Images: []provider.Image{img(1), img(2)}},
		{Role: provider.RoleToolResult, ToolImages: []provider.Image{img(3)}},
		{Role: provider.RoleUser, Text: "b", Images: []provider.Image{img(4)}},
	}
	out, ok := agent.ShrinkMedia(msgs, 0)
	if !ok || agent.CountMedia(out) != 2 {
		t.Fatalf("ok=%v count=%d", ok, agent.CountMedia(out))
	}
	if len(out[0].Images) != 0 || len(out[1].ToolImages) != 1 || len(out[2].Images) != 1 {
		t.Fatalf("not oldest first: %+v", out)
	}
	if !strings.Contains(out[0].Text, "Image 1 of 4") || !strings.Contains(out[0].Text, "Image 2 of 4") {
		t.Fatalf("notes = %q", out[0].Text)
	}
	if agent.CountMedia(msgs) != 4 || msgs[0].Text != "a" {
		t.Fatal("input changed")
	}
	if _, ok := agent.ShrinkMedia([]provider.Message{{Role: provider.RoleUser}}, 0); ok {
		t.Fatal("no images must report false")
	}
}

func TestIsMediaLimit(t *testing.T) {
	mk := func(status int, kind provider.ErrKind, msg string) error {
		return provider.NewError("p", "m", status, kind, msg)
	}
	yes := []error{
		mk(400, provider.KindInvalidRequest, "Too many images in request"),
		mk(0, provider.KindServer, "code too_many_pdfs"),
		mk(400, provider.KindInvalidRequest, "A request may include 20 images"),
	}
	no := []error{
		mk(400, provider.KindInvalidRequest, "image exceeds at most 5 MB"),
		mk(429, provider.KindRateLimit, "too many images"),
		mk(402, provider.KindQuota, "too many images"),
		mk(500, provider.KindServer, "too many images"),
		mk(400, provider.KindInvalidRequest, "bad request"),
	}
	for _, e := range yes {
		if !provider.IsMediaLimit(e) {
			t.Errorf("want media limit: %v", e)
		}
	}
	for _, e := range no {
		if provider.IsMediaLimit(e) {
			t.Errorf("want not media limit: %v", e)
		}
	}
}
