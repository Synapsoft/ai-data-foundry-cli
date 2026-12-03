package ops

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
)

// ErrFolderNotFound, ErrFolderNotEmpty and ErrFolderCountMismatch are why a folder delete was refused.
// The messages are specific sentences with counts, so callers distinguish them only with errors.Is.
var (
	ErrFolderNotFound      = errors.New("folder not found")
	ErrFolderNotEmpty      = errors.New("folder is not empty")
	ErrFolderCountMismatch = errors.New("folder contents changed since they were confirmed")
)

// FolderContents is what a folder held when it was checked: every folder below it
// (all levels) and the documents in the folder itself and in those subfolders.
type FolderContents struct {
	Subfolders int
	Documents  int64
}

// Folders is the folder itself plus every subfolder: how many folders a delete removes.
func (fc FolderContents) Folders() int { return fc.Subfolders + 1 }

// Empty reports whether the folder held nothing.
func (fc FolderContents) Empty() bool { return fc.Subfolders == 0 && fc.Documents == 0 }

// String reads like "2 subfolders and 3 documents".
func (fc FolderContents) String() string {
	return fmt.Sprintf("%s and %s", plural(int64(fc.Subfolders), "subfolder"), plural(fc.Documents, "document"))
}

func plural(n int64, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// folderRefusal shows a specific sentence while exposing the refusal reason (sentinel) via Unwrap.
type folderRefusal struct {
	reason   error
	msg      string
	contents FolderContents
}

func (e *folderRefusal) Error() string { return e.msg }
func (e *folderRefusal) Unwrap() error { return e.reason }

// RefusedContents returns what a folder held when a delete was refused because of it:
// ErrFolderNotEmpty or ErrFolderCountMismatch.
func RefusedContents(err error) (FolderContents, bool) {
	var r *folderRefusal
	if errors.As(err, &r) && (errors.Is(r.reason, ErrFolderNotEmpty) || errors.Is(r.reason, ErrFolderCountMismatch)) {
		return r.contents, true
	}
	return FolderContents{}, false
}

// countWorkers caps the parallel per-folder document counts.
const countWorkers = 8

// InspectFolder proves the folder exists and counts everything AIDF would delete with it.
// ⚠️ AIDF's DELETE folder route (the web file screen uses the same route) soft-deletes every subfolder and the
// documents in them too, with no empty-folder check and no 409. So this counts what would disappear before a delete.
// ⚠️ AIDF responses do not distinguish "missing folder" from "empty folder" — for a mistyped id or another project's id,
// ListFolders returns [] and CountFolderDocuments returns totalCount 0. So ListAllFolders fetches all project folders
// once to (a) prove the target exists and (b) collect every subfolder from the same list.
// Documents are counted per folder because the count route only sees direct children.
// Any failed lookup stops here so a delete never runs on a guess.
func InspectFolder(ctx context.Context, client *api.Client, projectID string, folderID int64) (FolderContents, error) {
	all, err := client.ListAllFolders(ctx, projectID)
	if err != nil {
		return FolderContents{}, fmt.Errorf("aborted the delete because the folder list could not be checked: %w", err)
	}
	exists := false
	children := map[int64][]int64{}
	for _, f := range all {
		if f.ID == folderID {
			exists = true
		}
		if f.ParentFolderID != nil {
			children[*f.ParentFolderID] = append(children[*f.ParentFolderID], f.ID)
		}
	}
	if !exists {
		return FolderContents{}, &folderRefusal{reason: ErrFolderNotFound,
			msg: fmt.Sprintf("folder %d was not found in this project, so it was not deleted", folderID)}
	}
	// seen guards against a parent cycle in a malformed listing.
	ids := []int64{folderID}
	seen := map[int64]bool{folderID: true}
	for i := 0; i < len(ids); i++ {
		for _, c := range children[ids[i]] {
			if !seen[c] {
				seen[c] = true
				ids = append(ids, c)
			}
		}
	}
	docs, err := countDocuments(ctx, client, projectID, ids)
	if err != nil {
		return FolderContents{}, fmt.Errorf("could not count the documents in folder %d, so nothing was deleted: %w", folderID, err)
	}
	return FolderContents{Subfolders: len(ids) - 1, Documents: docs}, nil
}

func countDocuments(ctx context.Context, client *api.Client, projectID string, folderIDs []int64) (int64, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		mu       sync.Mutex
		total    int64
		firstErr error
		wg       sync.WaitGroup
	)
	sem := make(chan struct{}, countWorkers)
	for _, id := range folderIDs {
		sem <- struct{}{}
		wg.Go(func() {
			defer func() { <-sem }()
			n, err := client.CountFolderDocuments(ctx, projectID, id)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("folder %d: %w", id, err)
					cancel()
				}
				return
			}
			total += n
		})
	}
	wg.Wait()
	return total, firstErr
}

// DeleteEmptyFolder deletes only an empty folder. If it has subfolders or documents, it refuses with
// ErrFolderNotEmpty and exposes the counts through RefusedContents. A race (TOCTOU) between the check and the delete remains.
func DeleteEmptyFolder(ctx context.Context, client *api.Client, projectID string, folderID int64) error {
	contents, err := InspectFolder(ctx, client, projectID, folderID)
	if err != nil {
		return err
	}
	if !contents.Empty() {
		return &folderRefusal{reason: ErrFolderNotEmpty, contents: contents,
			msg: fmt.Sprintf("folder %d holds %s, so nothing was deleted", folderID, contents)}
	}
	return client.DeleteFolder(ctx, projectID, folderID)
}

// DeleteFolderTree deletes the folder with all its subfolders and their documents, the way
// the web file screen does. confirmed is what the user agreed to delete, from an earlier
// InspectFolder. It counts again and refuses with ErrFolderCountMismatch when anything
// changed, so nothing the user did not see goes. Items added between this count and the
// DELETE still go; only the server could close that window.
func DeleteFolderTree(ctx context.Context, client *api.Client, projectID string, folderID int64, confirmed FolderContents) (FolderContents, error) {
	contents, err := InspectFolder(ctx, client, projectID, folderID)
	if err != nil {
		return FolderContents{}, err
	}
	if contents != confirmed {
		return FolderContents{}, &folderRefusal{reason: ErrFolderCountMismatch, contents: contents,
			msg: fmt.Sprintf("folder %d now holds %s, not the confirmed %s, so nothing was deleted", folderID, contents, confirmed)}
	}
	if err := client.DeleteFolder(ctx, projectID, folderID); err != nil {
		return FolderContents{}, err
	}
	return contents, nil
}
