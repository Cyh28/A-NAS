package domain_test

import (
	"strings"
	"testing"

	"github.com/zhongwater123/A-NAS/internal/videocut/domain"
)

func TestTheStyleIsWordsForThePlanningModel(t *testing.T) {
	for _, style := range domain.VenusStyles {
		said := domain.VenusStylePrompt(domain.VenusSettings{Style: style.ID})
		if (style.ID == domain.VenusStyleSmart) != (said == "") {
			t.Errorf("%s says %q", style.ID, said)
		}
	}
	// 人物优先 and 风景优先 ask for more of a kind, never for that kind alone.
	for _, style := range []string{domain.VenusStylePeople, domain.VenusStyleScenery} {
		if said := domain.VenusStylePrompt(domain.VenusSettings{Style: style}); !strings.Contains(said, "多用") || !strings.Contains(said, "照样") {
			t.Errorf("%s asks for that kind alone: %q", style, said)
		}
	}
	if said := domain.VenusStylePrompt(domain.VenusSettings{Style: domain.VenusStyleCustom, StyleText: "  先风景后人物\n"}); said != "先风景后人物" {
		t.Errorf("custom = %q", said)
	}
	if said := domain.VenusStylePrompt(domain.VenusSettings{Style: domain.VenusStyleCustom, StyleText: " "}); said != "" {
		t.Errorf("an empty custom box is 智能推荐, said %q", said)
	}
}
