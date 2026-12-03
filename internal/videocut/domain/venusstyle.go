package domain

import "strings"

// The style a member chose is words for the planning model, not a rule of
// its own (2026-12-02, #778; docs/specs/venus-start-prepare.md, 剪辑风格):
// each preset is a sentence, and 自定义 is what the member wrote.

// venusStyleWords are the presets' sentences. 人物优先 and 风景优先 ask
// for more of a kind, never for that kind alone. 智能推荐 says nothing: the
// model chooses as it would.
var venusStyleWords = map[string]string{
	VenusStylePeople:        "多用有人物的镜头，风景镜头照样可以用。",
	VenusStyleScenery:       "多用风景镜头，有人物的镜头照样可以用。",
	VenusStyleChronological: "镜头尽量按拍摄时间的先后排列。",
}

// VenusStylePrompt is what the planning prompt says of the chosen style:
// the preset's sentence, the member's words for 自定义, and nothing for
// 智能推荐 or 自定义 left empty.
func VenusStylePrompt(settings VenusSettings) string {
	if settings.Style == VenusStyleCustom {
		return strings.TrimSpace(settings.StyleText)
	}
	return venusStyleWords[settings.Style]
}

// VenusPlanning is what a project's style asks of the planning, in the
// terms a VideoCut job already takes (JobSettings, ai/anas_videocut/ops/
// brief.py): the style's sentence is the member's ask, put after the
// default instruction, and only 时间顺序 keeps the shooting order that
// instruction starts with. The other styles leave the order to the model,
// which is then told to keep each place's shots together (ORDER_ASKS in
// ai/anas_videocut/algo/prompts.py); which styles keep the shooting order
// waits for the user (docs/decisions/2026-12-03-venus-style-shot-order.md).
// Both are words in the prompt, not rules of their own (#778). The job that
// plans a Venus film takes these two fields; the song and the rest are the
// job's.
func VenusPlanning(settings VenusSettings) JobSettings {
	return JobSettings{Ask: VenusStylePrompt(settings), Chronological: settings.Style == VenusStyleChronological}
}
