// Package surveys owns configurable Mattermost surveys, responses, and campaigns.
package surveys

import (
	"errors"
	"time"
)

var (
	ErrNotFound          = errors.New("survey resource not found")
	ErrConflict          = errors.New("survey state conflict")
	ErrInvalidTransition = errors.New("invalid survey state transition")
	ErrExpired           = errors.New("survey expired")
	ErrWrongRespondent   = errors.New("survey respondent is not eligible")
	ErrResponseLocked    = errors.New("survey response cannot be changed")
	ErrInvalidTemplate   = errors.New("invalid survey template")
)

type SurveyType string

const (
	ConversationCSAT SurveyType = "conversation_csat"
	GeneralCampaign  SurveyType = "general_campaign"
)

type Settings struct {
	CentralEndEnabled        bool       `json:"central_end_enabled"`
	CloseConfirmationEnabled bool       `json:"close_confirmation_enabled"`
	AutomaticCSATEnabled     bool       `json:"automatic_csat_enabled"`
	CampaignsEnabled         bool       `json:"campaigns_enabled"`
	CampaignLaunchEnabled    bool       `json:"campaign_launch_enabled"`
	ResponseChangesEnabled   bool       `json:"allow_response_change"`
	ExportsEnabled           bool       `json:"exports_enabled"`
	SchedulingEnabled        bool       `json:"scheduling_enabled"`
	ConversationTemplateID   int64      `json:"conversation_template_id,omitempty"`
	GeneralTemplateID        int64      `json:"general_template_id,omitempty"`
	ExpectedBotUsername      string     `json:"expected_bot_username,omitempty"`
	ResolvedBotUserID        string     `json:"resolved_bot_user_id,omitempty"`
	ResolvedBotUsername      string     `json:"resolved_bot_username,omitempty"`
	CallbackBaseURL          string     `json:"callback_base_url,omitempty"`
	BotValidatedAt           *time.Time `json:"bot_validated_at,omitempty"`
	SendDelaySeconds         int        `json:"send_delay_seconds"`
	ConversationExpiryHours  int        `json:"conversation_expiry_hours"`
	CampaignExpiryDays       int        `json:"campaign_expiry_days"`
	CooldownHours            int        `json:"cooldown_hours"`
	LowScoreThreshold        int        `json:"low_score_threshold"`
	SatisfiedScoreThreshold  int        `json:"satisfied_score_threshold"`
	DeliveryRatePerMinute    int        `json:"delivery_rate_per_minute"`
	DeliveryBatchSize        int        `json:"batch_size"`
	MaxCampaignChannels      int        `json:"max_campaign_channels,omitempty"`
	DefaultLocale            string     `json:"default_locale"`
	MonthlyTimezone          string     `json:"monthly_timezone"`
	UpdatedBy                *int64     `json:"updated_by,omitempty"`
	UpdatedAt                time.Time  `json:"updated_at,omitempty"`
}

type TemplateOption struct {
	Label string `json:"label"`
	Value int64  `json:"value"`
}

type TemplateInput struct {
	Slug                                                string
	Type                                                SurveyType
	Name, Locale, Direction, Title, Message             string
	CloseConfirmationText, ThankYouText, LowScoreText   string
	ExpiredText, UnauthorizedText, AlreadyRespondedText string
	OptionLabels                                        []string
	AllowedVariables                                    []string
	Active                                              bool
}

type Template struct {
	ID             int64           `json:"id"`
	Slug           string          `json:"slug"`
	Type           SurveyType      `json:"survey_type"`
	Name           string          `json:"name"`
	Active         bool            `json:"is_active"`
	CurrentVersion int             `json:"current_version"`
	Version        TemplateVersion `json:"version"`
}

type TemplateVersion struct {
	ID, TemplateID                                                                                                                            int64
	Version                                                                                                                                   int
	Locale, Direction, Title, Message, CloseConfirmationText, ThankYouText, LowScoreText, ExpiredText, UnauthorizedText, AlreadyRespondedText string
	OptionLabels, AllowedVariables                                                                                                            []string
	CreatedAt                                                                                                                                 time.Time
}

type Survey struct {
	ID                                                                               int64
	Type                                                                             SurveyType
	TemplateVersionID                                                                int64
	CampaignID, NotificationID                                                       *int64
	ResolutionCycle                                                                  int
	RecipientUserID, MattermostTeamID, MattermostChannelID, RootPostID, SurveyPostID string
	DeliveryMode, Status, StatusReason, DeliveryKey                                  string
	RenderedContent                                                                  map[string]any
	ExpiresAt                                                                        time.Time
	CurrentScore                                                                     *int
	ResponseCount                                                                    int
}

type InteractiveRequest struct {
	Token, MattermostUserID, ChannelID, PostID string
	OccurredAt                                 time.Time
}

type InteractiveResult struct {
	SurveyID, ResponseID int64
	Score                int
	Changed              bool
	Message              string
}

type CampaignInput struct {
	Name              string         `json:"name"`
	TemplateVersionID int64          `json:"template_version_id"`
	TargetMode        string         `json:"target_mode"`
	Locale            string         `json:"locale"`
	AudienceRules     map[string]any `json:"audience_rules"`
	ScheduledAt       *time.Time     `json:"scheduled_at"`
	ExpiresAt         *time.Time     `json:"expires_at"`
}

type Campaign struct {
	ID                int64          `json:"id"`
	Name              string         `json:"name"`
	TargetMode        string         `json:"target_mode"`
	Status            string         `json:"status"`
	Locale            string         `json:"locale"`
	TemplateVersionID int64          `json:"template_version_id"`
	AudienceRules     map[string]any `json:"audience_rules"`
	ScheduledAt       *time.Time     `json:"scheduled_at,omitempty"`
	ExpiresAt         *time.Time     `json:"expires_at,omitempty"`
	CreatedBy         *int64         `json:"created_by,omitempty"`
	ConfirmedBy       *int64         `json:"confirmed_by,omitempty"`
	TotalTargets      int            `json:"total_targets"`
	SentCount         int            `json:"sent_count"`
	RespondedCount    int            `json:"responded_count"`
	FailedCount       int            `json:"failed_count"`
	SkippedCount      int            `json:"skipped_count"`
	CreatedAt         time.Time      `json:"created_at"`
	UpdatedAt         time.Time      `json:"updated_at"`
}

type AudienceTarget struct {
	ChannelID   string `json:"channel_id"`
	TeamID      string `json:"team_id"`
	ChannelName string `json:"channel_name"`
	TeamName    string `json:"team_name"`
}
type AudienceMember struct {
	UserID          string `json:"user_id"`
	ChannelID       string `json:"channel_id"`
	TeamID          string `json:"team_id"`
	Eligible        bool   `json:"eligible"`
	ExclusionReason string `json:"exclusion_reason,omitempty"`
}
type AudiencePreview struct {
	Targets          []AudienceTarget `json:"targets"`
	Members          []AudienceMember `json:"members"`
	EligibleChannels int              `json:"eligible_channels"`
	EligibleUsers    int              `json:"eligible_users"`
	ExcludedUsers    int              `json:"excluded_users"`
}

type Response struct {
	ID               int64     `json:"id"`
	SurveyID         int64     `json:"survey_id"`
	SurveyType       string    `json:"survey_type"`
	CampaignName     string    `json:"campaign_name,omitempty"`
	Conversation     string    `json:"conversation,omitempty"`
	UserID           string    `json:"user_id"`
	User             string    `json:"user"`
	Team             string    `json:"team"`
	Channel          string    `json:"channel"`
	Resolver         string    `json:"resolver"`
	Score            int       `json:"score"`
	RevisionCount    int       `json:"revision_count"`
	Changed          bool      `json:"changed"`
	FirstSubmittedAt time.Time `json:"first_submitted_at"`
	LastSubmittedAt  time.Time `json:"last_updated_at"`
}
type ResponseRevision struct {
	ID            int64     `json:"id"`
	ResponseID    int64     `json:"response_id"`
	PreviousScore *int      `json:"previous_score,omitempty"`
	NewScore      int       `json:"new_score"`
	ChangedAt     time.Time `json:"changed_at"`
	Source        string    `json:"source"`
}

type BatchResult struct {
	Processed int
	NextID    int64
	Complete  bool
}
type ExportJob struct {
	ID, RequestedBy      int64
	Status               string
	Filters              map[string]any
	ExpiresAt, CreatedAt time.Time
}
