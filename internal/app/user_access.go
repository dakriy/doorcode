package app

import (
	"context"
	"slices"

	"github.com/dakriy/doorcode/internal/auth"
	"github.com/dakriy/doorcode/internal/connector"
	"github.com/dakriy/doorcode/internal/rule"
)

// userAccess is what a user's page says about where they may go: each of
// their groups with its roles and access rules, whether their roles let
// them in everywhere, and the doors the rules reach.
type userAccess struct {
	Groups []accessGroup
	// Commands is true when the user's roles let their code open every
	// door at any time.
	Commands bool
	Doors    []accessRow
}

// accessGroup is one of a user's groups with its roles and access rules.
type accessGroup struct {
	Group nameRef
	Roles []string
	Rules []accessRule
}

// accessRule is an access rule of a user's group: its schedule and the
// zones it names.
type accessRule struct {
	Schedule nameRef
	Zones    []zoneSize
}

// zoneSize is a zone and how many of its doors are not deleted.
type zoneSize struct {
	Zone  nameRef
	Doors int
}

// accessRow is one door the access rules of a user's groups reach, with
// the group and schedule of each of those rules.
type accessRow struct {
	Door   nameRef
	Grants []grant
}

// grant is the group and schedule of an access rule.
type grant struct {
	Group    nameRef
	Schedule nameRef
}

// accessOf is what u's page says about where they may go.
func (a *App) accessOf(ctx context.Context, u connector.StoredUser) (userAccess, error) {
	n, err := a.names(ctx)
	if err != nil {
		return userAccess{}, err
	}
	rules, err := a.rules.Rules(ctx, 0)
	if err != nil {
		return userAccess{}, err
	}
	out := userAccess{Groups: []accessGroup{}, Commands: auth.UserOf(u).Has(auth.RoleDoorCommander), Doors: []accessRow{}}
	for _, g := range u.Groups {
		out.Groups = append(out.Groups, n.accessGroupOf(g, rules))
	}
	for _, da := range rule.Reachable(n.doors, u.Groups, rules) {
		out.Doors = append(out.Doors, n.accessRowOf(da))
	}
	return out, nil
}

// accessGroupOf is g with those of rules that name it, as a user's page
// shows them.
func (n names) accessGroupOf(g connector.UserGroup, rules []connector.StoredRule) accessGroup {
	out := accessGroup{Group: nameRef{ID: g.ID, Name: g.Name}, Roles: g.Roles, Rules: []accessRule{}}
	for _, r := range rules {
		if r.GroupID == g.ID {
			out.Rules = append(out.Rules, accessRule{Schedule: n.schedule(r.ScheduleID), Zones: n.zoneSizes(r.ZoneIDs)})
		}
	}
	return out
}

// zoneSizes is each zone among ids, in zone order, with how many of its
// doors are not deleted.
func (c catalog) zoneSizes(ids []int64) []zoneSize {
	out := []zoneSize{}
	for _, z := range c.zones {
		if slices.Contains(ids, z.ID) {
			out = append(out, zoneSize{Zone: zoneRef(z), Doors: c.doorsIn(z)})
		}
	}
	return out
}

// accessRowOf is da as a user's page lists it.
func (n names) accessRowOf(da rule.DoorAccess) accessRow {
	row := accessRow{Door: doorRef(da.Door)}
	for _, r := range da.Rules {
		row.Grants = append(row.Grants, grant{Group: n.group(r.GroupID), Schedule: n.schedule(r.ScheduleID)})
	}
	return row
}
