// Package backup saves everything GeoPulse knows in one encrypted file, and restores it. The files are the same as those of the Java backend, so either
// can restore what the other has made. It also saves the settings alone.
//
// A restore fills a second database while the application goes on. Then the databases change their names in one transaction, and the backend ends to
// start again with the restored one. A journal on the disk says at every moment how far that is.
package backup

import (
	"regexp"
	"time"
)

var name = regexp.MustCompile(`^geopulse-full-backup-\d{13}-[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}\.gpb$`)

// Latest returns when the newest backup in a directory was made, or the zero time when there is none.
func Latest(directory string) (time.Time, error) {
	files, err := list(directory)
	if err != nil || len(files) == 0 {
		return time.Time{}, err
	}
	return files[0].Modified, nil
}
