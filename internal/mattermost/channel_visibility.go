package mattermost

import (
	"fmt"
	"strings"
)

const (
	ChannelVisibilityPublic  = "public"
	ChannelVisibilityPrivate = "private"
)

// ChannelVisibilityFromType translates Mattermost's transport code into the application contract.
func ChannelVisibilityFromType(value string) (string, error) {
	switch strings.TrimSpace(value) {
	case "O":
		return ChannelVisibilityPublic, nil
	case "P":
		return ChannelVisibilityPrivate, nil
	default:
		return "", fmt.Errorf("unsupported Mattermost channel type %q", value)
	}
}

// ChannelTypeFromVisibility translates the application contract at the Mattermost boundary.
func ChannelTypeFromVisibility(value string) (string, error) {
	switch strings.TrimSpace(value) {
	case ChannelVisibilityPublic:
		return "O", nil
	case ChannelVisibilityPrivate:
		return "P", nil
	default:
		return "", fmt.Errorf("unsupported channel visibility %q", value)
	}
}

// ValidChannelVisibility reports whether value is a supported application visibility.
func ValidChannelVisibility(value string) bool {
	return value == ChannelVisibilityPublic || value == ChannelVisibilityPrivate
}
