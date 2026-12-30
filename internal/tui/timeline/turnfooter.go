package timeline

import (
	"fmt"
	"hash/fnv"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// RowTurnFooter is the kind of the Turn_Footer row (Requirement 22.21). The
// post-row pass of this file adds it under the last assistant message of a
// finished or interrupted turn.
const RowTurnFooter RowKind = "turn_footer"

// Width limits of the Turn_Footer (Requirement 22.22): the model needs
// FooterModelMin columns, and the duration is dropped from FooterModelMin up
// to FooterDurationMin-1 columns.
const (
	FooterModelMin    = 28
	FooterDurationMin = 36
)

// TurnInfo is the data of one Turn_Footer. It is the Ext of the row, so it
// holds only values; the width rules are applied when the row is drawn.
type TurnInfo struct {
	// Agent is the name as the Core sent it; the footer title-cases it.
	Agent string
	// Model is the model name, or its id when the catalog has no name.
	Model string
	// DurationMs is time_completed of the last assistant message minus
	// time_created of the user message that opened the turn.
	DurationMs  int64
	Interrupted bool
	// TokensIn is tokens_input + tokens_cache_read + tokens_cache_write and
	// TokensOut is tokens_output + tokens_reasoning, summed over the turn.
	TokensIn, TokensOut int64
	// Tools is the number of tool parts of the assistant messages of the turn.
	Tools int
	// TPS is the output speed when HasTPS.
	TPS    float64
	HasTPS bool
	// Level is the value of tui.turn_summary the row was built with (basic or
	// detailed; with off no row exists) and ShowTPS is tui.tps.
	Level   string
	ShowTPS bool
	// CompletedAt is time_completed of the last assistant message in
	// milliseconds, 0 while unknown. The fade-in starts from it.
	CompletedAt int64
}

// turn is one run of messages of a turn: the user message that opened it and
// the assistant messages that answer it.
type turn struct {
	user *store.MessageState
	asst []*store.MessageState
}

// turnsOf splits messages into turns. A turn is the run of assistant messages
// that share a turn_id, or, when turn_id is empty, the assistant messages after
// one user message (Requirement 22.21). Messages that carry a notice belong to
// no turn.
func turnsOf(msgs []*store.MessageState) []turn {
	var out []turn
	var user *store.MessageState
	key := ""
	open := false
	for _, m := range msgs {
		if m == nil || m.Meta.Notice != nil {
			continue
		}
		if m.Meta.Role == "user" {
			user, open = m, false
			continue
		}
		k := "u"
		if m.Meta.TurnID != "" {
			k = "t:" + m.Meta.TurnID
		}
		if !open || k != key {
			out = append(out, turn{user: user})
			key, open = k, true
		}
		t := &out[len(out)-1]
		t.asst = append(t.asst, m)
	}
	return out
}

// toolParts counts the tool parts of a message.
func toolParts(m *store.MessageState) int {
	n := 0
	for _, p := range m.Parts {
		if p.Part.Type == wire.PartTool {
			n++
		}
	}
	return n
}

// TurnInfos returns the footer data of every turn that has a footer, keyed by
// the id of the last assistant message of the turn. A turn has none while it
// runs, while its duration is unknown, or when no user message opened it
// (Requirement 22.21). modelName maps a model to its display name; nil keeps
// the id.
func TurnInfos(msgs []*store.MessageState, modelName func(provider, model string) string) map[string]TurnInfo {
	out := map[string]TurnInfo{}
	for _, t := range turnsOf(msgs) {
		if t.user == nil || len(t.asst) == 0 {
			continue
		}
		last := t.asst[len(t.asst)-1]
		meta := last.Meta
		aborted := meta.Outcome == "aborted"
		if !aborted && (meta.TimeCompleted <= 0 || meta.FinishReason == "tool_calls") {
			continue // the turn still runs
		}
		end := meta.TimeCompleted
		if end <= 0 {
			continue
		}
		dur := end - t.user.Meta.TimeCreated
		if t.user.Meta.TimeCreated <= 0 || dur < 0 {
			continue
		}
		info := TurnInfo{Agent: meta.Agent, DurationMs: dur, Interrupted: aborted, CompletedAt: end}
		info.Model = meta.ModelID
		if modelName != nil && meta.ModelID != "" {
			if n := modelName(meta.ProviderID, meta.ModelID); n != "" {
				info.Model = n
			}
		}
		steps := make([]Step, 0, len(t.asst))
		for _, m := range t.asst {
			mm := m.Meta
			info.TokensIn += mm.TokensInput + mm.TokensCacheRead + mm.TokensCacheWrite
			info.TokensOut += mm.TokensOutput + mm.TokensReasoning
			info.Tools += toolParts(m)
			steps = append(steps, Step{Tokens: mm.TokensOutput + mm.TokensReasoning, Created: mm.TimeCreated, Completed: mm.TimeCompleted})
		}
		info.TPS, info.HasTPS = TokensPerSecond(steps)
		out[meta.ID] = info
	}
	return out
}

// FooterDuration formats a duration in milliseconds for the footer.
func FooterDuration(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	s := ms / 1000
	switch {
	case ms < 1000:
		return "<1s"
	case s < 60:
		return strconv.FormatInt(s, 10) + "s"
	case s < 3600:
		return fmt.Sprintf("%dm %ds", s/60, s%60)
	}
	return fmt.Sprintf("%dh %dm", s/3600, s%3600/60)
}

func titleCase(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "Assistant"
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

// footerSeg is one piece of the footer: plain text and the token it is drawn in.
type footerSeg struct {
	text string
	tok  theme.Token
}

// agentMark is the mark and color of an agent, as on the Composer agent chip:
// a green ◆ for build, a blue ≡ for plan, a yellow ● for other agents.
func agentMark(agent string) (string, theme.Token) {
	switch strings.ToLower(agent) {
	case "", "build":
		return "◆", "success"
	case "plan":
		return "≡", "info"
	}
	return "●", "warning"
}

// agentName is the name the footer shows: Secure Build and Secure Plan for
// the built-in agents, as the Composer chip names them.
func agentName(agent string) string {
	switch strings.ToLower(agent) {
	case "", "build":
		return "Secure Build"
	case "plan":
		return "Secure Plan"
	}
	return titleCase(agent)
}

// footerSegments lists the pieces that fit the width rules, in order
// (Requirements 22.21 to 22.25).
func footerSegments(in TurnInfo, width int) []footerSeg {
	mark, tok := agentMark(in.Agent)
	segs := []footerSeg{{mark + " " + agentName(in.Agent), tok}}
	if width >= FooterModelMin && in.Model != "" {
		segs = append(segs, footerSeg{in.Model, "text-weak"})
	}
	if width < FooterModelMin || width >= FooterDurationMin {
		segs = append(segs, footerSeg{FooterDuration(in.DurationMs), "text-weak"})
	}
	if in.Interrupted {
		segs = append(segs, footerSeg{"interrupted", "text-weak"})
	}
	if in.Level == prefs.TurnSummaryDetailed {
		segs = append(segs,
			footerSeg{fmt.Sprintf("%d in", in.TokensIn), "text-weak"},
			footerSeg{fmt.Sprintf("%d out", in.TokensOut), "text-weak"},
			footerSeg{fmt.Sprintf("%d tools", in.Tools), "text-weak"})
	}
	if in.Level != prefs.TurnSummaryOff && in.ShowTPS && in.HasTPS {
		segs = append(segs, footerSeg{fmt.Sprintf("%.1f tok/s", in.TPS), "text-weak"})
	}
	return segs
}

// TurnFooter draws the footer lines of in at width. The pieces are joined with
// " · " and wrap onto further lines, so no piece is lost at a narrow width;
// every line is at most width cells wide. fade is how far the weak text has
// faded in, from 0 (text-weaker) to 1 (text-weak, the final color).
func TurnFooter(in TurnInfo, width int, prof theme.Profile, fade float64) []string {
	if width < 1 || in.Level == prefs.TurnSummaryOff {
		return nil
	}
	weak := weakPaint(prof, fade)
	pt := painter{p: prof}
	paint := func(s footerSeg) string {
		if s.tok != "text-weak" {
			return pt.paint(style{tok: s.tok, bold: true}, s.text)
		}
		return weak(s.text)
	}
	const sep = " · "
	var lines []string
	cur, curW := "", 0
	for _, s := range footerSegments(in, width) {
		text := s.text
		if render.Width(text) > width {
			text = render.Truncate(text, width)
			s.text = text
		}
		w := render.Width(text)
		switch {
		case curW == 0:
			cur, curW = paint(s), w
		case curW+len(sep)+w <= width:
			cur += weak(sep) + paint(s)
			curW += len(sep) + w
		default:
			lines = append(lines, cur)
			cur, curW = paint(s), w
		}
	}
	if curW > 0 {
		lines = append(lines, cur)
	}
	return lines
}

// weakPaint returns the painter of the text-weak token, blended from
// text-weaker by fade (render.FadeIn gives the end color while animations are
// off).
func weakPaint(prof theme.Profile, fade float64) func(string) string {
	pt := painter{p: prof}
	plain := func(s string) string { return pt.paint(style{tok: "text-weak"}, s) }
	if fade >= 1 || prof.NoColor || prof.Theme == nil {
		return plain
	}
	from, err1 := prof.Theme.Color(prof.Mode, "text-weaker")
	to, err2 := prof.Theme.Color(prof.Mode, "text-weak")
	if err1 != nil || err2 != nil {
		return plain
	}
	c := render.Blend(from, to, fade)
	return func(s string) string { return paintRGB(prof, c, s) }
}

// paintRGB draws s in the color c, reduced to the profile depth.
func paintRGB(prof theme.Profile, c theme.RGB, s string) string {
	if s == "" || prof.NoColor {
		return s
	}
	d := prof.Depth
	if !d.Valid() {
		d = theme.Truecolor
	}
	q, idx := theme.Quantize(c, d)
	var sgr string
	switch d {
	case theme.Color256:
		sgr = "38;5;" + strconv.Itoa(idx)
	case theme.Color16:
		if idx < 8 {
			sgr = strconv.Itoa(30 + idx)
		} else {
			sgr = strconv.Itoa(90 + idx - 8)
		}
	default:
		sgr = fmt.Sprintf("38;2;%d;%d;%d", q.R, q.G, q.B)
	}
	return render.Style("\x1b["+sgr+"m", s)
}

// clock is the wall clock of the fade-in; tests replace it.
var clock = time.Now

// fadeFraction is how far a row that appeared at the Unix time at (in
// milliseconds) has faded in now. Rows older than render.FadeDuration, rows of
// unknown time and every row while animations are off return 1.
func fadeFraction(at int64) float64 {
	if at <= 0 || !render.Animations() {
		return 1
	}
	el := clock().UnixMilli() - at
	if el >= render.FadeDuration.Milliseconds() {
		return 1
	}
	if el < 0 {
		el = 0
	}
	return float64(el) / float64(render.FadeDuration.Milliseconds())
}

// hashOf returns a positive version number for the values of a row.
func hashOf(parts ...any) int {
	h := fnv.New32a()
	fmt.Fprint(h, parts...)
	return int(h.Sum32() & 0x7fffffff)
}

// modelNamer reads display names from the state's model catalog.
func modelNamer(st *store.State) func(provider, model string) string {
	if st == nil {
		return nil
	}
	return func(provider, model string) string {
		for _, m := range st.Models.Models {
			if m.ProviderID == provider && m.ModelID == model && m.Name != "" {
				return m.Name
			}
		}
		return ""
	}
}

func init() {
	RegisterPostRowsPriority(100, turnFooterPass)
	RegisterRowRenderer(RowTurnFooter, func(row Row, ctx RowRenderCtx) []string {
		in, ok := row.Ext.(TurnInfo)
		if !ok {
			return nil
		}
		// A blank line under the footer separates the turn from the next one.
		return append(TurnFooter(in, ctx.Width, ctx.Profile, fadeFraction(in.CompletedAt)), "")
	})
}

// turnFooterPass adds the Turn_Footer rows (Requirements 22.21 to 22.25).
func turnFooterPass(rows []Row, ctx RowCtx) []Row {
	level, tps := prefs.TurnSummaryBasic, true
	if ctx.State != nil {
		level, tps = ctx.State.Prefs.TurnSummary(), ctx.State.Prefs.ShowTPS()
	}
	if level == prefs.TurnSummaryOff {
		return rows
	}
	infos := TurnInfos(ctx.Messages, modelNamer(ctx.State))
	if len(infos) == 0 {
		return rows
	}
	// lastRow[id] is the index of the last row of each message.
	lastRow := map[string]int{}
	for i, r := range rows {
		lastRow[r.MessageID] = i
	}
	type add struct {
		at  int
		row Row
	}
	var adds []add
	for _, t := range turnsOf(ctx.Messages) {
		if len(t.asst) == 0 {
			continue
		}
		lastMsg := t.asst[len(t.asst)-1]
		in, ok := infos[lastMsg.Meta.ID]
		if !ok {
			continue
		}
		at := -1
		for _, m := range t.asst {
			if i, ok := lastRow[m.Meta.ID]; ok && i > at {
				at = i
			}
		}
		if at < 0 {
			continue
		}
		in.Level, in.ShowTPS = level, tps
		adds = append(adds, add{at, Row{
			Kind: RowTurnFooter, ID: lastMsg.Meta.ID + "/turnfooter", MessageID: lastMsg.Meta.ID,
			Version: hashOf(in), Ext: in,
		}})
	}
	if len(adds) == 0 {
		return rows
	}
	sort.SliceStable(adds, func(i, j int) bool { return adds[i].at < adds[j].at })
	out := make([]Row, 0, len(rows)+len(adds))
	ai := 0
	for i, r := range rows {
		out = append(out, r)
		for ai < len(adds) && adds[ai].at == i {
			out = append(out, adds[ai].row)
			ai++
		}
	}
	return out
}
