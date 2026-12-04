// Package workspace carries the selected Workbench space through request and worker calls.
package workspace

import "context"

type scope struct {
	groupID   string
	canManage bool
}

type contextKey struct{}

// WithGroup selects the space of a stored resource when resuming background work.
func WithGroup(ctx context.Context, groupID string) context.Context {
	return WithAccess(ctx, groupID, false)
}

// WithAccess records the group access resolved for the authenticated caller.
func WithAccess(ctx context.Context, groupID string, canManage bool) context.Context {
	return context.WithValue(ctx, contextKey{}, scope{groupID: groupID, canManage: canManage})
}

func Group(ctx context.Context) string {
	s, _ := ctx.Value(contextKey{}).(scope)
	return s.groupID
}

func CanManage(ctx context.Context) bool {
	s, _ := ctx.Value(contextKey{}).(scope)
	return s.groupID == "" || s.canManage
}
