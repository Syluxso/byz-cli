package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Syluxso/byz-cli/internal/api"
)

// Defaults when --data does not name them. title and message are required
// by notifications; the rest of --data is stored on the notification.
const (
	defaultNoteTitle   = "Hello"
	defaultNoteMessage = "hello world"
)

var (
	noteUser     string
	noteUserUUID string
	noteOrg      string
	noteData     string
)

var notificationCmd = &cobra.Command{
	Use:   "notification",
	Short: "Send one in-app notification to a user",
	Long: `Sends one in-app notification through the profile's notifications service.

The operator token is byz-admin, so --org may be any org on that install.
With no --data the title is "Hello" and the message is "hello world".

--data is a JSON object. title becomes the title, and body (or message)
becomes the message. Every other field, including html, is stored on the
notification as data.

  byz --profile dev notification --user-uuid 11111111-1111-1111-1111-111111111111 --org swell
  byz --profile dev notification --user 11111111-1111-1111-1111-111111111111 --org swell \
      --data '{"title":"Lane 3","body":"Your heat is on deck","html":true}'`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		userID, err := noteUserID()
		if err != nil {
			return err
		}
		title, message, data, err := noteContent(noteData)
		if err != nil {
			return err
		}
		p, iam, err := iamAs(cmd)
		if err != nil {
			return err
		}
		ctx := context.Background()
		o, err := resolveOrg(ctx, iam, noteOrg)
		if err != nil {
			return err
		}
		token, err := operator(p)
		if err != nil {
			return err
		}
		created, err := api.New(p.Notifications, token).CreateInApp(ctx, api.InAppInput{
			OrganizationID: o.ID,
			UserID:         userID,
			Title:          title,
			Message:        message,
			Data:           data,
			Source:         "byz-cli",
		})
		if err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "notifications %s\n", p.Notifications)
		fmt.Fprintf(cmd.OutOrStdout(), "sent %s to user %s in org %s\n  title    %s\n  message  %s\n",
			orDash(created.ID), userID, o.Slug, title, message)
		return nil
	},
}

func noteUserID() (string, error) {
	a := strings.TrimSpace(noteUser)
	b := strings.TrimSpace(noteUserUUID)
	if a != "" && b != "" && a != b {
		return "", errors.New("--user and --user-uuid name different users")
	}
	id := a
	if id == "" {
		id = b
	}
	if !uuidRe.MatchString(id) {
		return "", errors.New("--user (or --user-uuid) must be the user's id")
	}
	return id, nil
}

// noteContent turns --data into the title, message, and leftover data object.
// An empty --data is the hello-world default and sends no data object.
func noteContent(raw string) (title, message string, data map[string]any, err error) {
	title, message = defaultNoteTitle, defaultNoteMessage
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return title, message, nil, nil
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(raw), &obj); err != nil {
		return "", "", nil, errors.New(`--data must be a JSON object, for example {"title":"Hello","body":"hello world","html":true}`)
	}
	if v, ok := obj["title"]; ok {
		s, ok := v.(string)
		if !ok || strings.TrimSpace(s) == "" {
			return "", "", nil, errors.New("--data title must be a non-empty string")
		}
		title = s
		delete(obj, "title")
	}
	if v, ok := obj["body"]; ok {
		s, ok := v.(string)
		if !ok || strings.TrimSpace(s) == "" {
			return "", "", nil, errors.New("--data body must be a non-empty string")
		}
		message = s
		delete(obj, "body")
	} else if v, ok := obj["message"]; ok {
		s, ok := v.(string)
		if !ok || strings.TrimSpace(s) == "" {
			return "", "", nil, errors.New("--data message must be a non-empty string")
		}
		message = s
		delete(obj, "message")
	}
	delete(obj, "message")
	if len(obj) == 0 {
		return title, message, nil, nil
	}
	return title, message, obj, nil
}

func init() {
	notificationCmd.Flags().StringVar(&noteUser, "user", "", "the user's id")
	notificationCmd.Flags().StringVar(&noteUserUUID, "user-uuid", "", "the user's id (same as --user)")
	notificationCmd.Flags().StringVar(&noteOrg, "org", "", "org id or slug (required)")
	notificationCmd.Flags().StringVar(&noteData, "data", "", "JSON object; title and body set the text, other fields are stored as data")
	root.AddCommand(notificationCmd)
}
