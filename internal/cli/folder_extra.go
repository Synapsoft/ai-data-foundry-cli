package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
)

const folderTreeMaxDepth = 10

var folderScopes = []string{"all", "owner", "member"}

// folderManageHint appends the required permission to a 403 from visibility commands. Code and exit code are unchanged.
func folderManageHint(err error) error {
	var ae *api.APIError
	if errors.As(err, &ae) && ae.Status == http.StatusForbidden {
		ae.Message += ". Folder visibility requires the member.manage permission (check with aidf project access)"
	}
	return err
}

// folderGrantList is the --grant user id list, comma-separated or repeated.
type folderGrantList struct {
	set    bool
	values []string
}

func (l *folderGrantList) String() string { return strings.Join(l.values, ",") }

func (l *folderGrantList) Set(v string) error {
	l.set = true
	for _, part := range strings.Split(v, ",") {
		if p := strings.TrimSpace(part); p != "" {
			l.values = append(l.values, p)
		}
	}
	return nil
}

func bindFolderTree(fs *flag.FlagSet) func(context.Context, *call) error {
	depth := fs.Int("depth", 0, "depth to show, 1-10 (server default 3); counts always include all descendants")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		if *depth < 0 || *depth > folderTreeMaxDepth {
			return usageError("--depth must be 1-%d: %d", folderTreeMaxDepth, *depth)
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		t, err := cl.GetFolderTree(ctx, project, *depth)
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printRaw(t.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "FOLDER\tID\tDOCUMENTS\tDIRECT")
		fmt.Fprintf(tw, "/\t-\t%d\t%d\n", t.Root.DocumentCount, t.Root.DirectDocumentCount)
		var walk func(nodes []api.FolderTreeNode, depth int)
		walk = func(nodes []api.FolderTreeNode, depth int) {
			for _, n := range nodes {
				fmt.Fprintf(tw, "%s%s\t%d\t%d\t%d\n", strings.Repeat("  ", depth), n.Name, n.ID, n.DocumentCount, n.DirectDocumentCount)
				walk(n.Children, depth+1)
			}
		}
		walk(t.Folders, 1)
		return tw.Flush()
	}
}

func bindFolderRename(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(2); err != nil {
			return err
		}
		id, err := positiveIDArg("folderId", c.args[0])
		if err != nil {
			return err
		}
		name := strings.TrimSpace(c.args[1])
		if name == "" {
			return usageError("folder name is empty")
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		f, err := cl.RenameFolder(ctx, project, id, name)
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printRaw(f.Raw)
		}
		_, err = fmt.Fprintf(c.app.Stdout, "%d\t%s\n", f.ID, f.Name)
		return err
	}
}

func bindFolderAccess(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		ov, err := cl.GetFolderAccessOverview(ctx, project)
		if err != nil {
			return folderManageHint(err)
		}
		if c.g.json {
			return c.printRaw(ov.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "ID\tNAME\tPARENT\tCONFIGURED\tEFFECTIVE\tINHERITED\tGRANTS")
		for _, a := range ov.Items {
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%t\t%d\n", a.FolderID, a.Name, folderCell(a.ParentFolderID), orDash(a.ConfiguredScope), a.EffectiveScope, a.Inherited, a.GrantCount)
		}
		return tw.Flush()
	}
}

func bindFolderInheritedVisibility(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(1); err != nil {
			return err
		}
		id, err := positiveIDArg("folderId", c.args[0])
		if err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		v, err := cl.GetInheritedVisibility(ctx, project, id)
		if err != nil {
			return folderManageHint(err)
		}
		if c.g.json {
			return c.printRaw(v.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "SCOPE\tSOURCE_FOLDER_ID\tSOURCE_FOLDER\tGRANTED_USER_IDS")
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", v.Scope, folderCell(v.SourceFolderID), orDash(v.SourceFolderName), docDash(strings.Join(v.GrantedUserIDs, ",")))
		return tw.Flush()
	}
}

// bindFolderVisibility changes folder visibility. The server checks member.manage in both the guard and the service.
func bindFolderVisibility(fs *flag.FlagSet) func(context.Context, *call) error {
	scope := fs.String("scope", "", "visibility: all, owner, or member (required). all clears this folder's setting and named members so it follows the parent")
	var grants folderGrantList
	fs.Var(&grants, "grant", "user ids who can view when scope=member (comma-separated or repeated); replaces the current named members")
	yes := confirmFlag(fs, "confirm changing who can view the folder and its subfolders")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(1); err != nil {
			return err
		}
		id, err := positiveIDArg("folderId", c.args[0])
		if err != nil {
			return err
		}
		if !slices.Contains(folderScopes, *scope) {
			return usageError("--scope must be one of %s: %q", strings.Join(folderScopes, ", "), *scope)
		}
		if grants.set && *scope != "member" {
			return usageError("--grant requires --scope member")
		}
		if err := needYes(*yes, "folder visibility changes who can view folder %d and its subfolders. With --scope member, named members of subfolders who cannot access this folder are also removed.", id); err != nil {
			return err
		}
		var send []string
		if *scope == "member" {
			send = orEmpty(grants.values)
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		res, err := cl.SetFolderVisibility(ctx, project, id, *scope, send)
		if err != nil {
			return folderManageHint(err)
		}
		switch *scope {
		case "all":
			c.notice("cleared the visibility setting and named members of folder %d; it now follows the parent folder (check with aidf folder inherited-visibility %d)", id, id)
		case "owner":
			c.notice("folder %d is now visible only to the project owner and admin roles (including subfolders)", id)
		case "member":
			c.notice("folder %d is now visible only to owner and admin roles and %d named members (including subfolders)", id, len(send))
		}
		if res.PrunedFolderCount > 0 {
			c.notice("removed named members without access to this folder from %d subfolder(s)", res.PrunedFolderCount)
		}
		if c.g.json {
			return c.printRaw(res.Raw)
		}
		configured := "none"
		if res.ConfiguredScope != nil {
			configured = *res.ConfiguredScope
		}
		_, err = fmt.Fprintf(c.app.Stdout, "%d\t%s\n", res.FolderID, configured)
		return err
	}
}
