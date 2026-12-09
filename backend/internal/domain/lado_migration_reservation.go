package domain

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A migration track (#128) is a folder whose name starts with "migrations"
// and that holds numbered SQL files, "<number>_<name>.sql". LADO reserves
// the next number of a sequential track for each task that adds a migration
// to it, so parallel tasks do not take the same one; a timestamp track
// numbers its files by time and follows the repository's own rules.
var ladoMigrationFilePattern = regexp.MustCompile(`(^|/)(migrations[^/]*)/(\d+)_[^/]+\.sql$`)

// LadoMigrationTimestampWidth is the fewest digits of a timestamp track's
// largest number: a sequential track never reaches it, a UTC time does.
const LadoMigrationTimestampWidth = 14

// LadoMigrationFileInfo is what a migration file's path says: its track (the
// folder, as the path names it), its number and how many digits it has.
type LadoMigrationFileInfo struct {
	Track  string
	Number int64
	Width  int
}

// LadoMigrationFile reads a migration file's path, relative to the
// repository root with "/" between segments. ok is false for any other path,
// and for a number too large to read.
func LadoMigrationFile(path string) (LadoMigrationFileInfo, bool) {
	m := ladoMigrationFilePattern.FindStringSubmatchIndex(path)
	if m == nil {
		return LadoMigrationFileInfo{}, false
	}
	digits := path[m[6]:m[7]]
	number, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return LadoMigrationFileInfo{}, false
	}
	// The track ends where the folder name ends: m[5] is the end of group 2.
	return LadoMigrationFileInfo{Track: path[:m[5]], Number: number, Width: len(digits)}, true
}

// LadoMigrationKind is how a track numbers its files.
type LadoMigrationKind string

// Track kinds. LADO reserves numbers only on a sequential track.
const (
	LadoMigrationSequential LadoMigrationKind = "sequential"
	LadoMigrationTimestamp  LadoMigrationKind = "timestamp"
)

// LadoMigrationTrackKind returns how the track of the files numbers them:
// timestamp when its largest number has LadoMigrationTimestampWidth digits
// or more, sequential otherwise. Paths that are not migration files are left
// out; with none left the kind is empty, for a folder without files is no
// track. A track that changed to time numbers counts as timestamp, its older
// NNNN files notwithstanding.
func LadoMigrationTrackKind(files []string) LadoMigrationKind {
	top, ok := ladoMigrationTop(files)
	if !ok {
		return ""
	}
	if top.Width >= LadoMigrationTimestampWidth {
		return LadoMigrationTimestamp
	}
	return LadoMigrationSequential
}

// LadoMigrationTrack is one track of a repository: its folder, its kind, and
// its largest number and that file's digits (a reservation's floor and
// width).
type LadoMigrationTrack struct {
	Folder string
	Kind   LadoMigrationKind
	Max    int64
	Width  int
}

// LadoMigrationTracks groups a repository's file list into tracks, in the
// order of their folders. Paths that are not migration files are left out.
func LadoMigrationTracks(files []string) []LadoMigrationTrack {
	byFolder := map[string][]string{}
	var folders []string
	for _, file := range files {
		info, ok := LadoMigrationFile(file)
		if !ok {
			continue
		}
		if _, seen := byFolder[info.Track]; !seen {
			folders = append(folders, info.Track)
		}
		byFolder[info.Track] = append(byFolder[info.Track], file)
	}
	slices.Sort(folders)
	tracks := make([]LadoMigrationTrack, 0, len(folders))
	for _, folder := range folders {
		top, _ := ladoMigrationTop(byFolder[folder])
		tracks = append(tracks, LadoMigrationTrack{
			Folder: folder, Kind: LadoMigrationTrackKind(byFolder[folder]), Max: top.Number, Width: top.Width,
		})
	}
	return tracks
}

// ladoMigrationTop returns the migration file of files with the largest
// number; ok is false when none is a migration file.
func ladoMigrationTop(files []string) (LadoMigrationFileInfo, bool) {
	var top LadoMigrationFileInfo
	found := false
	for _, file := range files {
		info, ok := LadoMigrationFile(file)
		if !ok {
			continue
		}
		if !found || info.Number > top.Number || (info.Number == top.Number && info.Width > top.Width) {
			top, found = info, true
		}
	}
	return top, found
}

// LadoPlanMigrationTracks returns the track folders the plan's affected paths
// add to, in trackFolders' order: those a glob's fixed prefix (by path
// segments, without case) is the folder or lies inside it. A wider glob, such
// as "backend/**", does not name a track, and trackFolders holds only folders
// that have migration files (LadoMigrationTracks), so a new empty folder is
// no track either.
func LadoPlanMigrationTracks(affectedPaths, trackFolders []string) []string {
	var tracks []string
	for _, folder := range trackFolders {
		folderPrefix := ladoGlobPrefix(strings.TrimSuffix(folder, "/"))
		if len(folderPrefix) == 0 || slices.Contains(tracks, folder) {
			continue
		}
		for _, glob := range affectedPaths {
			if segmentPrefix(folderPrefix, ladoGlobPrefix(glob)) {
				tracks = append(tracks, folder)
				break
			}
		}
	}
	return tracks
}

// LadoMigrationReleaseReason says why LADO released a reservation.
type LadoMigrationReleaseReason string

// Release reasons: the task was cancelled, its plan no longer adds to the
// track, or LADO reserved a new number on the track for it. A merged task's
// reservation stays open: its number is on the base by then.
const (
	LadoMigrationCancelled  LadoMigrationReleaseReason = "cancelled"
	LadoMigrationSuperseded LadoMigrationReleaseReason = "superseded"
	LadoMigrationRenumbered LadoMigrationReleaseReason = "renumbered"
)

// Valid reports whether r is one of the release reasons.
func (r LadoMigrationReleaseReason) Valid() bool {
	switch r {
	case LadoMigrationCancelled, LadoMigrationSuperseded, LadoMigrationRenumbered:
		return true
	default:
		return false
	}
}

// LadoMigrationReservation is a migration number LADO set aside for a task
// on one track of one repository (Repo is empty for a single-repository
// project, the child repository's folder in a workspace). A reservation is
// open until ReleasedAt is set; a task holds at most one open reservation per
// repository and track, and no two open reservations of a project share a
// number on the same track.
type LadoMigrationReservation struct {
	ID             string
	ProjectID      ProjectID
	TaskID         LadoTaskID
	Repo           string
	Track          string
	Number         int64
	Width          int
	ReservedAt     time.Time
	ReleasedAt     *time.Time
	ReleasedReason LadoMigrationReleaseReason
}

// Open reports whether the reservation still holds its number.
func (r LadoMigrationReservation) Open() bool {
	return r.ReleasedAt == nil
}

// Prefix returns the number as a file name starts with it, "0023_".
func (r LadoMigrationReservation) Prefix() string {
	return fmt.Sprintf("%0*d_", r.Width, r.Number)
}

// FileName returns the migration file's name for the given name, without
// the folder: "0023_<name>.sql".
func (r LadoMigrationReservation) FileName(name string) string {
	return r.Prefix() + name + ".sql"
}

// LadoMigrationClash is a sequential track on which the base took, since the
// head's merge base, a number at least the smallest one the head adds: the
// head's new files on the track (HeadFiles) and the largest number the base
// has there now (TipMax), which the task's next reservation must exceed.
type LadoMigrationClash struct {
	Track     string   `json:"track"`
	HeadFiles []string `json:"headFiles"`
	TipMax    int64    `json:"tipMax"`
}
