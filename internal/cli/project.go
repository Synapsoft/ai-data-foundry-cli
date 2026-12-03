package cli

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
)

// projectOptString is a string flag sent only when given. It distinguishes an empty string (clear the description) from unset.
type projectOptString struct{ v *string }

func (o *projectOptString) String() string { return deref(o.v) }

func (o *projectOptString) Set(s string) error {
	o.v = &s
	return nil
}

// projectKV is one row of a KEY VALUE table.
type projectKV struct{ key, value string }

func (c *call) projectKVTable(rows []projectKV) error {
	tw := c.table()
	fmt.Fprintln(tw, "KEY\tVALUE")
	for _, r := range rows {
		fmt.Fprintf(tw, "%s\t%s\n", r.key, r.value)
	}
	return tw.Flush()
}

func projectBoolCell(b *bool) string {
	if b == nil {
		return ""
	}
	return strconv.FormatBool(*b)
}

func projectIntCell(n *int64) string {
	if n == nil {
		return ""
	}
	return strconv.FormatInt(*n, 10)
}

// projectName trims --name. The server would store an empty name after trimming (on update), so it is rejected here.
func projectName(v string) (string, error) {
	name := strings.TrimSpace(v)
	if name == "" {
		return "", usageError("--name is empty")
	}
	return name, nil
}

// printProjectID prints the publicId of the created or updated project, or the raw server response with --json.
func (c *call) printProjectID(p *api.ProjectDetail) error {
	if c.g.json {
		return c.printRaw(p.Raw)
	}
	_, err := fmt.Fprintln(c.app.Stdout, p.PublicID)
	return err
}

func bindProjectGet(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		p, err := cl.GetProject(ctx, project)
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printRaw(p.Raw)
		}
		return c.projectKVTable([]projectKV{
			{"publicId", p.PublicID},
			{"name", p.Name},
			{"description", deref(p.Description)},
			{"owner", p.UserID},
			{"ownerName", deref(p.OwnerName)},
			{"isOwner", projectBoolCell(p.IsOwner)},
			{"isAdmin", projectBoolCell(p.IsAdmin)},
			{"isDefault", strconv.FormatBool(p.IsDefault)},
			{"downloadEnabled", strconv.FormatBool(p.DownloadEnabled)},
			{"autoAssignEnabled", strconv.FormatBool(p.AutoAssignEnabled)},
			{"activeFlowId", deref(p.ActiveFlowID)},
			{"createdAt", p.CreatedAt},
			{"updatedAt", p.UpdatedAt},
		})
	}
}

// bindProjectCreate creates a project. If creating the --default-flow flow fails, the project is kept.
func bindProjectCreate(fs *flag.FlagSet) func(context.Context, *call) error {
	name := fs.String("name", "", "project name (required)")
	var description projectOptString
	fs.Var(&description, "description", "project description")
	var download, autoAssign optionalBool
	fs.Var(&download, "download", "allow members to download: true|false (server default if omitted)")
	fs.Var(&autoAssign, "auto-assign", "auto-assign reviewers to added files: true|false (server default if omitted)")
	defaultFlow := fs.Bool("default-flow", false, "create the default \"parse only\" flow and make it active")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		n, err := projectName(*name)
		if err != nil {
			return err
		}
		req := api.ProjectCreate{Name: n, Description: description.v, DownloadEnabled: download.v, AutoAssignEnabled: autoAssign.v}
		if *defaultFlow {
			req.DefaultFlow = defaultFlow
		}
		cl, err := c.client()
		if err != nil {
			return err
		}
		p, err := cl.CreateProject(ctx, req)
		if err != nil {
			return err
		}
		if *defaultFlow && p.ActiveFlowID == nil {
			c.notice("project created, but the default flow could not be created; set one with aidf --project %s flow use parse", p.PublicID)
		}
		return c.printProjectID(p)
	}
}

func bindProjectUpdate(fs *flag.FlagSet) func(context.Context, *call) error {
	var name, description projectOptString
	fs.Var(&name, "name", "new name")
	fs.Var(&description, "description", "new description (\"\" clears it)")
	var download, autoAssign optionalBool
	fs.Var(&download, "download", "allow members to download: true|false")
	fs.Var(&autoAssign, "auto-assign", "auto-assign reviewers to added files: true|false")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		req := api.ProjectUpdate{Description: description.v, DownloadEnabled: download.v, AutoAssignEnabled: autoAssign.v}
		if name.v != nil {
			n, err := projectName(*name.v)
			if err != nil {
				return err
			}
			req.Name = &n
		}
		if req.Empty() {
			return usageError("nothing to update; give at least one of --name, --description, --download, --auto-assign")
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		p, err := cl.UpdateProject(ctx, project, req)
		if err != nil {
			return err
		}
		return c.printProjectID(p)
	}
}

func bindProjectDefaultStatus(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		cl, err := c.client()
		if err != nil {
			return err
		}
		st, err := cl.DefaultProjectStatus(ctx)
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printRaw(st.Raw)
		}
		_, err = fmt.Fprintln(c.app.Stdout, st.Exists)
		return err
	}
}

// bindProjectCreateDefault creates the default project. If one already exists, the server does not create a new one: it renames that project
// and overwrites its description with the given value (or the server's default text). So look it up first, and if one exists, stop without sending anything.
func bindProjectCreateDefault(fs *flag.FlagSet) func(context.Context, *call) error {
	name := fs.String("name", "", "project name (required)")
	var description projectOptString
	fs.Var(&description, "description", "project description (server default if omitted)")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		n, err := projectName(*name)
		if err != nil {
			return err
		}
		cl, err := c.client()
		if err != nil {
			return err
		}
		existing, err := findDefaultProject(ctx, cl)
		if err != nil {
			return err
		}
		if existing != nil {
			return &Error{Code: "default_project_exists", Exit: ExitConflict, Details: &ErrorDetails{ProjectID: existing.PublicID},
				Message: fmt.Sprintf("Default project %s (%q) already exists. Nothing was changed: create-default would rename it and overwrite its description. To rename it, run: aidf --project %s project update --name <name>",
					existing.PublicID, existing.Name, existing.PublicID)}
		}
		p, err := cl.CreateDefaultProject(ctx, n, description.v)
		if err != nil {
			return err
		}
		return c.printProjectID(p)
	}
}

// findDefaultProject returns the default project owned by the API key user, or nil if there is none.
// The project summary list has no isDefault, so it reads owned projects one by one. The default project is always an owned project.
func findDefaultProject(ctx context.Context, cl *api.Client) (*api.ProjectDetail, error) {
	projects, err := cl.ListProjects(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range projects {
		d, err := cl.GetProject(ctx, p.ID)
		if err != nil {
			// A project it cannot read (no permission, or deleted meanwhile) is not an owned project, so skip it. One such project does not stop the command.
			if isNotFound(err) || isForbidden(err) {
				continue
			}
			return nil, err
		}
		// The server sets isDefault to true only when the requester owns the project. If isOwner is present, check it as well.
		if d.IsDefault && (d.IsOwner == nil || *d.IsOwner) {
			return d, nil
		}
	}
	return nil, nil
}

func bindProjectMembers(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		ms, err := cl.ListProjectMembers(ctx, project)
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printRaw(ms.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "USER_ID\tNAME\tSTATUS\tADMIN\tROLE\tREVIEW_ROLE")
		for _, m := range ms.Items {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%t\t%s\t%s\n", m.UserID, deref(m.Name), m.Status, m.IsAdmin, m.RbacRoleName, deref(m.Role))
		}
		return tw.Flush()
	}
}

func bindProjectMemberSources(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		res, err := cl.MemberIngestionSourceCounts(ctx, project)
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printRaw(res.Raw)
		}
		ids := make([]string, 0, len(res.Counts))
		for id := range res.Counts {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		tw := c.table()
		fmt.Fprintln(tw, "USER_ID\tSOURCES")
		for _, id := range ids {
			fmt.Fprintf(tw, "%s\t%d\n", id, res.Counts[id])
		}
		return tw.Flush()
	}
}

func bindProjectRoles(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		roles, err := cl.ListProjectRoles(ctx, project)
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printRaw(roles.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "ID\tNAME\tKIND\tPERMISSIONS\tCATEGORIES")
		for _, r := range roles.Items {
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\n", r.ID, r.Name, r.RoleKind, strings.Join(r.PermissionKeys, ","), strings.Join(r.CategoryKeys, ","))
		}
		return tw.Flush()
	}
}

func bindProjectPermissions(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		cat, err := cl.PermissionCatalog(ctx, project)
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printRaw(cat.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "KEY\tGROUP\tNAME\tDESCRIPTION")
		for _, p := range cat.Items {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", p.Key, p.Group, p.Name, p.Description)
		}
		return tw.Flush()
	}
}

func bindProjectAccess(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		a, err := cl.ProjectAccess(ctx, project)
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printRaw(a.Raw)
		}
		if err := c.projectKVTable([]projectKV{
			{"isOwner", strconv.FormatBool(a.IsOwner)},
			{"isAdmin", strconv.FormatBool(a.IsAdmin)},
			{"roleKind", deref(a.RoleKind)},
			{"roleId", projectIntCell(a.RoleID)},
			{"roleName", deref(a.RoleName)},
			{"allowedCategoryKeys", strings.Join(a.AllowedCategoryKeys, ",")},
		}); err != nil {
			return err
		}
		fmt.Fprintln(c.app.Stdout)
		tw := c.table()
		fmt.Fprintln(tw, "PERMISSION")
		for _, p := range a.Permissions {
			fmt.Fprintln(tw, p)
		}
		return tw.Flush()
	}
}

func bindProjectInvitations(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		inv, err := cl.ListProjectInvitations(ctx, project)
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printRaw(inv.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "ID\tEMAIL\tSTATUS\tREVIEW_ROLE\tROLE_ID\tUPDATED")
		for _, i := range inv.Items {
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\n", i.ID, i.Email, i.Status, deref(i.Role), projectIntCell(i.RoleID), i.UpdatedAt)
		}
		return tw.Flush()
	}
}

// maxInviteTokenBytes caps the invite token length. Server-issued tokens are 64 hex characters.
const maxInviteTokenBytes = 512

// bindProjectAcceptInvite joins a project with an invite token. The token is secret and never printed in output or errors.
// An argument of "-" reads it from stdin (keeping it out of shell history and process lists). A full invite email link also works; the token is extracted.
func bindProjectAcceptInvite(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(1); err != nil {
			return err
		}
		token, err := c.inviteToken(c.args[0])
		if err != nil {
			return err
		}
		cl, err := c.client()
		if err != nil {
			return err
		}
		res, err := cl.AcceptInvitation(ctx, token)
		if err != nil {
			return err
		}
		c.notice("joined project %s", res.ProjectPublicID)
		if c.g.json {
			return c.printRaw(res.Raw)
		}
		_, err = fmt.Fprintln(c.app.Stdout, res.ProjectPublicID)
		return err
	}
}

func (c *call) inviteToken(arg string) (string, error) {
	raw := arg
	if arg == "-" {
		b, err := c.readInput("-", "invite token")
		if err != nil {
			return "", err
		}
		raw = string(bytes.TrimSpace(b))
	}
	raw = strings.TrimSpace(raw)
	if strings.Contains(raw, "token=") {
		if u, err := url.Parse(raw); err == nil {
			raw = u.Query().Get("token")
		}
	}
	if raw == "" {
		return "", usageError("invite token is empty")
	}
	if len(raw) > maxInviteTokenBytes || strings.ContainsAny(raw, " \t\r\n") {
		return "", usageError("not a valid invite token; pass the token or link from the invite email as is")
	}
	return raw, nil
}
