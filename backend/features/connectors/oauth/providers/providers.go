// Package providers holds the OAuth providers Foundation knows (forge
// 26a-2, documentation/Connectors.md › Built in forge 26a-2): Google,
// Microsoft, Slack, Meta (forge 66d-2), LinkedIn (forge 62h-3a) X (forge 62h-3b) and GitHub (forge 393e). Each is metadata only; connector types name one in
// Type.OAuth, or let a connection choose one (Type.OAuth.Field).
package providers

import (
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// The providers' ids.
const (
	Google    = "google"
	Microsoft = "microsoft"
	Slack     = "slack"
	Meta      = "meta"
	LinkedIn  = "linkedin"
	X         = "x"
	GitHub    = "github"
)

// MetaGraph is the Graph API version Meta's sign-in and the social.meta
// type speak (forge 66d-2).
const MetaGraph = "v21.0"

// Scopes the mail, calendar, chat and docs types ask for.
const (
	GoogleMail          = "https://mail.google.com/"
	GoogleCalendar      = "https://www.googleapis.com/auth/calendar"
	GoogleDriveReadonly = "https://www.googleapis.com/auth/drive.readonly"
	GoogleAdwords       = "https://www.googleapis.com/auth/adwords"
	MicrosoftIMAP       = "https://outlook.office.com/IMAP.AccessAsUser.All"
	MicrosoftPOP        = "https://outlook.office.com/POP.AccessAsUser.All"
	MicrosoftSMTP       = "https://outlook.office.com/SMTP.Send"
	MicrosoftCalendars  = "https://graph.microsoft.com/Calendars.ReadWrite"
	MicrosoftChannelMsg = "https://graph.microsoft.com/ChannelMessage.Send"
)

// GoogleProvider is Google's: offline access with consent every time, so
// each sign-in gives a refresh token; the account is the id_token's email.
func GoogleProvider() connectors.OAuthProvider {
	return connectors.OAuthProvider{
		ID: Google, Title: "Google",
		AuthorizeURL:  "https://accounts.google.com/o/oauth2/v2/auth",
		TokenURL:      "https://oauth2.googleapis.com/token",
		RevokeURL:     "https://oauth2.googleapis.com/revoke",
		PKCE:          true,
		Extra:         map[string]string{"access_type": "offline", "prompt": "consent", "include_granted_scopes": "true"},
		DefaultScopes: []string{"openid", "email"},
		Scopes: map[string]string{
			"openid":            "Signs in with OpenID Connect (the id_token)",
			"email":             "Reads the account's email address",
			"profile":           "Reads the account's name and picture",
			GoogleMail:          "Reads, sends and deletes the account's Gmail over IMAP, POP and SMTP",
			GoogleCalendar:      "Reads and changes every calendar the account can reach",
			GoogleDriveReadonly: "Reads the files in the account's Drive, such as its Google Docs",
			"https://www.googleapis.com/auth/calendar.events":   "Reads and changes events on the account's calendars",
			"https://www.googleapis.com/auth/calendar.readonly": "Reads the account's calendars",
			GoogleAdwords: "Reads the Google Ads accounts the account can reach (reporting only in Axiom)",
		},
		AccountField: "id_token.email",
		Unticks:      true,
		Register:     "https://console.cloud.google.com/apis/credentials",
		Guide:        "administration/sign-in-with-google",
	}
}

// MicrosoftProvider is the Microsoft identity platform (v2.0): the
// directory comes from the registration (common when empty). One token
// is for one resource, so a choice asks for outlook.office.com scopes
// (IMAP, POP, SMTP) or graph.microsoft.com ones, never both.
func MicrosoftProvider() connectors.OAuthProvider {
	return connectors.OAuthProvider{
		ID: Microsoft, Title: "Microsoft",
		AuthorizeURL:  "https://login.microsoftonline.com/{tenant}/oauth2/v2.0/authorize",
		TokenURL:      "https://login.microsoftonline.com/{tenant}/oauth2/v2.0/token",
		TenantSegment: true,
		PKCE:          true,
		DefaultScopes: []string{"openid", "profile", "offline_access"},
		Scopes: map[string]string{
			"openid":                                "Signs in with OpenID Connect (the id_token)",
			"profile":                               "Reads the account's name and user name",
			"email":                                 "Reads the account's email address",
			"offline_access":                        "Keeps access while the person is away (a refresh token)",
			MicrosoftIMAP:                           "Reads and changes the mailbox over IMAP",
			MicrosoftPOP:                            "Reads the mailbox over POP3",
			MicrosoftSMTP:                           "Sends mail as the account over SMTP",
			MicrosoftCalendars:                      "Reads and changes the account's calendars through Microsoft Graph",
			"https://graph.microsoft.com/User.Read": "Reads the account's profile through Microsoft Graph",
			"https://graph.microsoft.com/Mail.ReadWrite":           "Reads and changes the mailbox through Microsoft Graph",
			"https://graph.microsoft.com/Chat.ReadWrite":           "Reads and sends Teams chat messages",
			MicrosoftChannelMsg:                                    "Sends messages to Teams channels",
			"https://graph.microsoft.com/ChannelMessage.Read.All":  "Reads messages in Teams channels",
			"https://graph.microsoft.com/ChannelMessage.ReadWrite": "Edits and deletes the account's own messages in Teams channels",
			"https://graph.microsoft.com/Team.ReadBasic.All":       "Reads the names of the Teams teams the account is in",
			"https://graph.microsoft.com/Channel.ReadBasic.All":    "Reads the names of Teams channels",
			"https://graph.microsoft.com/ChannelMember.Read.All":   "Reads who is in a Teams channel",
			"https://graph.microsoft.com/Files.ReadWrite.All":      "Uploads files shared in Teams channels and chats",
		},
		AccountField: "id_token.preferred_username",
		Register:     "https://entra.microsoft.com/#view/Microsoft_AAD_RegisteredApps/ApplicationsListBlade",
	}
}

// SlackProvider is Slack's OAuth v2 (a bot token for the workspace): no
// PKCE for confidential apps, scopes joined by commas, the account the
// workspace and the person who installed it.
func SlackProvider() connectors.OAuthProvider {
	return connectors.OAuthProvider{
		ID: Slack, Title: "Slack",
		AuthorizeURL:   "https://slack.com/oauth/v2/authorize",
		TokenURL:       "https://slack.com/api/oauth.v2.access",
		RevokeURL:      "https://slack.com/api/auth.revoke",
		ScopeSeparator: ",",
		Scopes: map[string]string{
			"channels:read":    "Lists the workspace's public channels",
			"channels:history": "Reads messages in public channels the app is in",
			"groups:read":      "Lists private channels the app is in",
			"groups:history":   "Reads messages in private channels the app is in",
			"im:read":          "Lists direct messages with the app",
			"im:history":       "Reads direct messages with the app",
			"chat:write":       "Posts, edits and deletes the app's messages",
			"reactions:read":   "Reads reactions",
			"reactions:write":  "Adds and removes the app's reactions",
			"files:read":       "Reads files shared where the app is",
			"files:write":      "Uploads files as the app",
			"users:read":       "Reads the workspace's members",
			"users:read.email": "Reads members' email addresses",
			"team:read":        "Reads the workspace's name and domain",
			// the bot's (forge 26j-3d)
			"app_mentions:read":    "Hears messages that mention the app",
			"channels:join":        "Joins public channels",
			"im:write":             "Starts direct messages with members",
			"chat:write.customize": "Posts under an agent's own name and picture",
		},
		AccountField: "{team.id}/{authed_user.id}",
		Register:     "https://api.slack.com/apps",
	}
}

// MetaProvider is Facebook Login for Business (forge 66d-2): no refresh
// tokens, so the code's short-lived token is traded for a long-lived one
// (60 days) with fb_exchange_token, and traded again before it ends; the
// account is the person's name. Page tokens read with a long-lived token
// do not expire.
func MetaProvider() connectors.OAuthProvider {
	return connectors.OAuthProvider{
		ID: Meta, Title: "Facebook",
		AuthorizeURL:   "https://www.facebook.com/" + MetaGraph + "/dialog/oauth",
		TokenURL:       "https://graph.facebook.com/" + MetaGraph + "/oauth/access_token",
		PKCE:           true,
		ScopeSeparator: ",",
		Scopes: map[string]string{
			"pages_show_list":           "Lists the Facebook Pages the person manages",
			"pages_read_engagement":     "Reads a Page's posts, their reactions and comments",
			"pages_manage_posts":        "Publishes and deletes a Page's posts",
			"read_insights":             "Reads a Page's insights (reach, impressions, followers)",
			"business_management":       "Reaches Pages owned through a Meta Business account",
			"instagram_basic":           "Reads the Instagram professional account linked to a Page",
			"instagram_content_publish": "Publishes images and carousels to that Instagram account",
			"instagram_manage_insights": "Reads that Instagram account's insights",
			"ads_read":                  "Reads the ad accounts the person may see: campaigns and their spend",
		},
		UserInfoURL:  "https://graph.facebook.com/" + MetaGraph + "/me?fields=id,name",
		AccountField: "name",
		Register:     "https://developers.facebook.com/apps",
		Exchange:     &connectors.OAuthExchange{Grant: "fb_exchange_token", Param: "fb_exchange_token"},
	}
}

// LinkedInProvider is Sign In with LinkedIn using OpenID Connect plus
// Share on LinkedIn (forge 62h-3a): a web app's code flow with its
// client secret in the token request (LinkedIn takes PKCE only from
// native apps), scopes joined by spaces, the account the person's name
// from /v2/userinfo. Ordinary apps get no refresh token: an access token
// lasts 60 days, then the connection is signed in again.
func LinkedInProvider() connectors.OAuthProvider {
	return connectors.OAuthProvider{
		ID: LinkedIn, Title: "LinkedIn",
		AuthorizeURL: "https://www.linkedin.com/oauth/v2/authorization",
		TokenURL:     "https://www.linkedin.com/oauth/v2/accessToken",
		RevokeURL:    "https://www.linkedin.com/oauth/v2/revoke",
		Scopes: map[string]string{
			"openid":          "Signs in with LinkedIn (OpenID Connect)",
			"profile":         "Reads the person's name and picture",
			"w_member_social": "Publishes and deletes posts as the person",
			"r_ads":           "Reads the person's LinkedIn ad accounts and campaigns (Advertising API)",
			"r_ads_reporting": "Reads the ad accounts' reporting: spend, impressions, clicks, conversions (Advertising API)",
		},
		UserInfoURL:  "https://api.linkedin.com/v2/userinfo",
		AccountField: "name",
		Register:     "https://www.linkedin.com/developers/apps",
	}
}

// XProvider is X's OAuth 2.0 with PKCE (forge 62h-3b): a confidential
// client authenticates at the token endpoint with HTTP Basic, scopes
// joined by spaces, offline.access for a refresh token (an access token
// lasts two hours), the account the person's @username from
// /2/users/me. Each tenant registers its own X app and pays X for its
// own use of the API.
func XProvider() connectors.OAuthProvider {
	return connectors.OAuthProvider{
		ID: X, Title: "X",
		AuthorizeURL: "https://x.com/i/oauth2/authorize",
		TokenURL:     "https://api.x.com/2/oauth2/token",
		RevokeURL:    "https://api.x.com/2/oauth2/revoke",
		PKCE:         true,
		TokenAuth:    "basic",
		Scopes: map[string]string{
			"tweet.read":     "Reads posts and their counts",
			"tweet.write":    "Publishes and deletes posts as the person",
			"users.read":     "Reads the person's account and follower count",
			"media.write":    "Uploads images for posts",
			"offline.access": "Keeps the sign-in with a refresh token",
		},
		UserInfoURL:  "https://api.x.com/2/users/me",
		AccountField: "data.username",
		Register:     "https://developer.x.com/en/portal/dashboard",
	}
}

// GitHubOffline is the scope that asks GitHub for an expiring token with a
// refresh token.
const GitHubOffline = "offline_access"

// GitHubProvider is GitHub's sign-in through a GitHub App (forge 393e),
// never an OAuth App: what the person's token may do is what the App was
// given (contents, pull requests, making repositories) on the accounts
// that installed it, so no scope names it. The token lasts eight hours
// and the refresh token, replaced at each use, six months. AppPage is
// where an account installs the App or chooses more repositories for it.
func GitHubProvider() connectors.OAuthProvider {
	return connectors.OAuthProvider{
		ID: GitHub, Title: "GitHub",
		AuthorizeURL:  "https://github.com/login/oauth/authorize",
		TokenURL:      "https://github.com/login/oauth/access_token",
		PKCE:          true,
		DefaultScopes: []string{GitHubOffline},
		Scopes: map[string]string{
			GitHubOffline: "Keeps the sign-in with a refresh token; what Axiom may do is what its GitHub App was allowed on each account",
		},
		UserInfoURL:  "https://api.github.com/user",
		AccountField: "login",
		Register:     "https://github.com/settings/apps/new",
		AppPage:      "https://github.com/apps/{app}/installations/new",
		Expired:      []string{"bad_refresh_token"},
	}
}

// All are every provider here.
func All() []connectors.OAuthProvider {
	return []connectors.OAuthProvider{GoogleProvider(), MicrosoftProvider(), SlackProvider(), MetaProvider(), LinkedInProvider(), XProvider(), GitHubProvider()}
}

// Contribute registers them.
func Contribute(reg *extensions.Registry) {
	for _, p := range All() {
		connectors.ContributeOAuthProvider(reg, "connectors", p)
	}
}
