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
	if said := domain.VenusStylePrompt(domain.VenusSettings{Style: "people"}); !strings.Contains(said, "照样") {
		t.Errorf("人物优先 asks for more people, not people alone: %q", said)
	}
	if said := domain.VenusStylePrompt(domain.VenusSettings{Style: "custom", StyleText: "  先风景后人物\n"}); said != "先风景后人物" {
		t.Errorf("custom = %q", said)
	}
	if said := domain.VenusStylePrompt(domain.VenusSettings{Style: "custom", StyleText: " "}); said != "" {
		t.Errorf("an empty custom box is 智能推荐, said %q", said)
	}
}
