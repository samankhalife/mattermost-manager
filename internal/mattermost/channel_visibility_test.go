package mattermost

import "testing"

func TestChannelVisibilityConversions(t *testing.T) {
	for typ, visibility := range map[string]string{"O": ChannelVisibilityPublic, "P": ChannelVisibilityPrivate} {
		got, err := ChannelVisibilityFromType(typ)
		if err != nil || got != visibility {
			t.Fatalf("ChannelVisibilityFromType(%q)=(%q,%v)", typ, got, err)
		}
		gotType, err := ChannelTypeFromVisibility(visibility)
		if err != nil || gotType != typ {
			t.Fatalf("ChannelTypeFromVisibility(%q)=(%q,%v)", visibility, gotType, err)
		}
	}
	for _, value := range []string{"I", "G", "D", "", "unknown"} {
		if _, err := ChannelVisibilityFromType(value); err == nil {
			t.Fatalf("expected remote type %q to fail", value)
		}
	}
	for _, value := range []string{"O", "P", "I", "", "unknown"} {
		if _, err := ChannelTypeFromVisibility(value); err == nil {
			t.Fatalf("expected application visibility %q to fail", value)
		}
	}
}
