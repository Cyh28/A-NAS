package domain

import "strings"

// The style a member chose is words for the planning model, not a rule of
// its own (2026-12-02, #778; docs/specs/venus-start-prepare.md, 剪辑风格):
// a preset is a sentence, and the member's own words (styleText) follow it
// whatever the style (docs/decisions/2026-12-03-venus-style-shot-order.md).

// venusStyleWords are the presets' sentences, without a full stop: the
// planning joins them with ；. 人物优先 and 风景优先 ask for more of a
// kind, never for that kind alone. 时间顺序 says nothing here: it keeps the
// shooting order (VenusPlanning), and the default instruction starts with
// 按拍摄时间顺序. 智能推荐 says nothing: the model chooses as it would.
var venusStyleWords = map[string]string{
	VenusStylePeople:  "多用有人物的镜头，风景镜头照样可以用",
	VenusStyleScenery: "多用风景镜头，有人物的镜头照样可以用",
}

// VenusStylePrompt is what the planning prompt says of the chosen style:
// the preset's sentence, then the member's words, joined by ；. 自定义 is
// the member's words alone, and with none, as with 智能推荐, it says
// nothing.
func VenusStylePrompt(settings VenusSettings) string {
	var said []string
	if words := venusStyleWords[settings.Style]; words != "" {
		said = append(said, words)
	}
	if own := strings.TrimSpace(settings.StyleText); own != "" {
		said = append(said, own)
	}
	return strings.Join(said, "；")
}

// VenusPlanning is what a project's style asks of the planning, in the
// terms a VideoCut job already takes (JobSettings, ai/anas_videocut/ops/
// brief.py): the style's words are the member's ask, put after the default
// instruction, and only 时间顺序 keeps the shooting order that instruction
// starts with. The other styles leave the order to the model, which is then
// told to keep each place's shots together (ORDER_ASKS in
// ai/anas_videocut/algo/prompts.py). Both are words in the prompt, not
// rules of their own (#778). The job that plans a Venus film takes these
// two fields; the song and the rest are the job's.
func VenusPlanning(settings VenusSettings) JobSettings {
	return JobSettings{Ask: VenusStylePrompt(settings), Chronological: settings.Style == VenusStyleChronological}
}
