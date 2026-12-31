package backup

import (
	"context"
	"os"
	"strconv"
	"strings"

	"github.com/tess1o/geopulse/backend-go/internal/apprise"
	"github.com/tess1o/geopulse/backend-go/internal/background"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
)

// Config returns the settings as they are now.
func (s *Service) Config(ctx context.Context) (*Config, error) {
	v, err := s.settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	const health = "backup.health.apprise."
	c := &Config{Scheduled: v.Bool("backup.scheduled.enabled"), Cron: v.String("backup.scheduled.cron"), Path: v.String("backup.local.path"), Keep: v.Int("backup.retention.count"),
		TimeoutMinutes: v.Int("backup.operation.timeout-minutes"), MaxAgeDays: v.Int("backup.health.max-age-days"), Apprise: v.Bool(health + "enabled"),
		Mode: apprise.URLs, Destination: v.String(health + "destination"), ConfigKey: v.String(health + "config-key"), Tag: v.String(health + "tag")}
	if v.String(health+"routing-mode") == string(apprise.KeyTag) {
		c.Mode = apprise.KeyTag
	}
	password, err := v.Secret("backup.password")
	c.PasswordConfigured = strings.TrimSpace(password) != ""
	return c, err
}

func checkPassword(password string) error {
	if password == "" {
		return errInvalid("Backup password is required")
	}
	if n := length(password); n < 12 || n > mostPassword {
		return errInvalid("Backup password must be between 12 and 1024 characters")
	}
	return nil
}

func (c *Config) check(passwordConfigured bool) error {
	new := c.Password != nil && *c.Password != ""
	switch {
	case strings.TrimSpace(c.Cron) == "":
		return errInvalid("A valid cron expression is required")
	case strings.TrimSpace(c.Path) == "":
		return errInvalid("Backup folder path is required")
	case c.Keep < 1 || c.Keep > 365:
		return errInvalid("Retention count must be between 1 and 365")
	case c.TimeoutMinutes < 1 || c.TimeoutMinutes > 1440:
		return errInvalid("Operation timeout must be between 1 and 1440 minutes")
	case c.MaxAgeDays < 0 || c.MaxAgeDays > 365:
		return errInvalid("Backup health age must be between 0 and 365 days")
	case c.Apprise && (c.Mode == apprise.KeyTag && strings.TrimSpace(c.ConfigKey) == "" || c.Mode != apprise.KeyTag && strings.TrimSpace(c.Destination) == ""):
		return errInvalid("Configure an Apprise destination or config key before enabling backup health alerts")
	case new && checkPassword(*c.Password) != nil:
		return checkPassword(*c.Password)
	case c.Scheduled && !new && !passwordConfigured:
		return errInvalid("Configure a backup password before enabling scheduled backups")
	}
	if c.Scheduled {
		if _, err := background.ParseSchedule(c.Cron); err != nil {
			return errInvalid("A valid cron expression is required: " + err.Error())
		}
	}
	return writable(c.Path)
}

// writable creates the directory if necessary.
func writable(directory string) error {
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return errInvalid("Backup folder is not writable")
	}
	f, err := os.CreateTemp(directory, ".geopulse-*")
	if err != nil {
		return errInvalid("Backup folder is not writable")
	}
	f.Close()
	os.Remove(f.Name())
	return nil
}

// Configure changes the settings, all or none.
func (s *Service) Configure(ctx context.Context, by settings.By, c *Config) error {
	before, err := s.Config(ctx)
	if err != nil {
		return err
	}
	if err := c.check(before.PasswordConfigured); err != nil {
		return err
	}
	if c.Mode == "" {
		c.Mode = apprise.URLs
	}
	var changes []settings.Change
	if c.Password != nil && *c.Password != "" {
		changes = append(changes, settings.Change{Key: "backup.password", Value: *c.Password})
	}
	for _, f := range []struct{ key, old, new string }{
		{"scheduled.enabled", strconv.FormatBool(before.Scheduled), strconv.FormatBool(c.Scheduled)},
		{"scheduled.cron", before.Cron, c.Cron},
		{"local.path", before.Path, c.Path},
		{"retention.count", strconv.Itoa(before.Keep), strconv.Itoa(c.Keep)},
		{"operation.timeout-minutes", strconv.Itoa(before.TimeoutMinutes), strconv.Itoa(c.TimeoutMinutes)},
		{"health.max-age-days", strconv.Itoa(before.MaxAgeDays), strconv.Itoa(c.MaxAgeDays)},
		{"health.apprise.enabled", strconv.FormatBool(before.Apprise), strconv.FormatBool(c.Apprise)},
		{"health.apprise.routing-mode", string(before.Mode), string(c.Mode)},
		{"health.apprise.destination", before.Destination, c.Destination},
		{"health.apprise.config-key", before.ConfigKey, c.ConfigKey},
		{"health.apprise.tag", before.Tag, c.Tag},
	} {
		if f.old != f.new { // only these are worth an entry in the audit log
			changes = append(changes, settings.Change{Key: "backup." + f.key, Value: f.new})
		}
	}
	return s.settings.ChangeTogether(ctx, by, changes)
}

func (s *Service) setPassword(ctx context.Context, by settings.By, password string) error {
	if err := checkPassword(password); err != nil {
		return err
	}
	return s.settings.Change(ctx, by, settings.Change{Key: "backup.password", Value: password})
}
