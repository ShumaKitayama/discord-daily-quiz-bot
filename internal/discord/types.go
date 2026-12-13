package discord

import (
	"strconv"
	"strings"
)

// Interaction, callback, component, and permission constants.
const (
	InteractionTypePing               = 1
	InteractionTypeApplicationCommand = 2
	InteractionTypeMessageComponent   = 3

	CallbackTypePong                     = 1
	CallbackTypeChannelMessageWithSource = 4
	CallbackTypeUpdateMessage            = 7

	MessageFlagEphemeral = 64

	ComponentTypeActionRow = 1
	ComponentTypeButton    = 2

	ButtonStylePrimary   = 1
	ButtonStyleSecondary = 2
	ButtonStyleSuccess   = 3
	ButtonStyleDanger    = 4

	OptionTypeSubCommand = 1

	PermAdministrator = 0x8
	PermManageGuild   = 0x20
)

// User is a Discord user.
type User struct {
	ID         string `json:"id"`
	Username   string `json:"username"`
	GlobalName string `json:"global_name"`
}

// Member is a guild member inside an interaction.
type Member struct {
	User        *User    `json:"user"`
	Nick        string   `json:"nick"`
	Roles       []string `json:"roles"`
	Permissions string   `json:"permissions"`
}

// GuildMember is returned by GET /guilds/{guild.id}/members/{user.id}.
type GuildMember struct {
	User  *User    `json:"user"`
	Roles []string `json:"roles"`
}

// Option is a slash command option or subcommand.
type Option struct {
	Name    string   `json:"name"`
	Type    int      `json:"type"`
	Value   any      `json:"value,omitempty"`
	Options []Option `json:"options,omitempty"`
}

// InteractionData covers both application commands and message components.
type InteractionData struct {
	Name          string   `json:"name"`
	Options       []Option `json:"options,omitempty"`
	CustomID      string   `json:"custom_id,omitempty"`
	ComponentType int      `json:"component_type,omitempty"`
}

// Interaction is an incoming Discord interaction payload.
type Interaction struct {
	ID        string           `json:"id"`
	Type      int              `json:"type"`
	GuildID   string           `json:"guild_id"`
	ChannelID string           `json:"channel_id"`
	Member    *Member          `json:"member"`
	User      *User            `json:"user"`
	Data      *InteractionData `json:"data"`
}

// Embed is a Discord rich embed.
type Embed struct {
	Title       string  `json:"title,omitempty"`
	Description string  `json:"description,omitempty"`
	Color       int     `json:"color,omitempty"`
	Footer      *Footer `json:"footer,omitempty"`
}

// Footer is an embed footer.
type Footer struct {
	Text string `json:"text"`
}

// Component is an ActionRow or Button.
type Component struct {
	Type       int         `json:"type"`
	Style      int         `json:"style,omitempty"`
	Label      string      `json:"label,omitempty"`
	CustomID   string      `json:"custom_id,omitempty"`
	Disabled   bool        `json:"disabled,omitempty"`
	Components []Component `json:"components,omitempty"`
}

// AllowedMentions restricts mention notifications.
type AllowedMentions struct {
	Parse []string `json:"parse"`
	Users []string `json:"users,omitempty"`
}

// InteractionResponse is the HTTP response to an interaction.
type InteractionResponse struct {
	Type int                      `json:"type"`
	Data *InteractionResponseData `json:"data,omitempty"`
}

// InteractionResponseData is the message payload of an interaction response.
type InteractionResponseData struct {
	Content         string           `json:"content,omitempty"`
	Embeds          []Embed          `json:"embeds,omitempty"`
	Components      []Component      `json:"components,omitempty"`
	Flags           int              `json:"flags,omitempty"`
	AllowedMentions *AllowedMentions `json:"allowed_mentions,omitempty"`
}

// CreateMessageRequest is the body of POST /channels/{id}/messages.
type CreateMessageRequest struct {
	Content         string           `json:"content,omitempty"`
	Embeds          []Embed          `json:"embeds,omitempty"`
	Components      []Component      `json:"components,omitempty"`
	AllowedMentions *AllowedMentions `json:"allowed_mentions,omitempty"`
}

// UserID returns the invoking user's ID.
func (i *Interaction) UserID() string {
	if i.Member != nil && i.Member.User != nil {
		return i.Member.User.ID
	}
	if i.User != nil {
		return i.User.ID
	}
	return ""
}

// SubCommand returns the subcommand name and its options.
func (i *Interaction) SubCommand() (string, []Option) {
	if i.Data == nil {
		return "", nil
	}
	for _, o := range i.Data.Options {
		if o.Type == OptionTypeSubCommand {
			return o.Name, o.Options
		}
	}
	return "", nil
}

// StringOption returns a string option value.
func StringOption(opts []Option, name string) string {
	for _, o := range opts {
		if o.Name == name {
			if s, ok := o.Value.(string); ok {
				return s
			}
		}
	}
	return ""
}

// IntOption returns an integer option value.
func IntOption(opts []Option, name string) (int, bool) {
	for _, o := range opts {
		if o.Name == name {
			switch v := o.Value.(type) {
			case float64:
				return int(v), true
			case int:
				return v, true
			}
		}
	}
	return 0, false
}

// HasManageGuild reports whether a permission bitfield string includes MANAGE_GUILD or ADMINISTRATOR.
func HasManageGuild(perms string) bool {
	v, err := strconv.ParseUint(strings.TrimSpace(perms), 10, 64)
	if err != nil {
		return false
	}
	return v&(PermManageGuild|PermAdministrator) != 0
}
