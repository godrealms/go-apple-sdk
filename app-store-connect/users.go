package AppStoreConnect

import "context"

// UsersService provides access to /v1/users, the team member catalog.
//
// See https://developer.apple.com/documentation/appstoreconnectapi/users
type UsersService struct {
	svc *Service
}

// User is a typed alias for a JSON:API users resource.
type User = Resource[UserAttributes]

// UserAttributes models the attributes of a users resource.
//
// Reference: https://developer.apple.com/documentation/appstoreconnectapi/user/attributes
type UserAttributes struct {
	Username            string   `json:"username,omitempty"`
	FirstName           string   `json:"firstName,omitempty"`
	LastName            string   `json:"lastName,omitempty"`
	Roles               []string `json:"roles,omitempty"`
	AllAppsVisible      *bool    `json:"allAppsVisible,omitempty"`
	ProvisioningAllowed *bool    `json:"provisioningAllowed,omitempty"`
}

// ListUsersResponse is the decoded response for [UsersService.List].
type ListUsersResponse struct {
	Data     []User          `json:"data"`
	Included []Resource[any] `json:"included,omitempty"`
	Links    *Links          `json:"links,omitempty"`
}

// List returns a page of users matching the query.
func (s *UsersService) List(ctx context.Context, query *Query) (*ListUsersResponse, error) {
	var doc Document[UserAttributes]
	if err := s.svc.do(ctx, "GET", "/v1/users", query, nil, &doc); err != nil {
		return nil, err
	}
	data, err := doc.AsCollection()
	if err != nil {
		return nil, err
	}
	return &ListUsersResponse{Data: data, Included: doc.Included, Links: doc.Links}, nil
}

// ListIterator returns a paginator that walks every page of users.
func (s *UsersService) ListIterator(query *Query) *Paginator[UserAttributes] {
	return newPaginator[UserAttributes](s.svc, "/v1/users", query)
}

// ListAll fetches every page of users matching query.
func (s *UsersService) ListAll(ctx context.Context, query *Query) ([]User, error) {
	return s.ListIterator(query).All(ctx)
}

// Get fetches a single user by resource id.
func (s *UsersService) Get(ctx context.Context, id string, query *Query) (*User, error) {
	if isBlank(id) {
		return nil, &ClientError{Message: "Users.Get: id is required"}
	}
	var doc Document[UserAttributes]
	if err := s.svc.do(ctx, "GET", buildPath("/v1/users", id), query, nil, &doc); err != nil {
		return nil, err
	}
	return doc.AsResource()
}

// UserUpdate collects the mutable attributes and relationships on a user.
// Only the fields set via setters are sent.
type UserUpdate struct {
	attrs          map[string]any
	visibleAppIDs  []string
	hasVisibleApps bool
}

// NewUserUpdate returns an empty [UserUpdate].
func NewUserUpdate() *UserUpdate { return &UserUpdate{attrs: make(map[string]any)} }

func (u *UserUpdate) ensure() {
	if u.attrs == nil {
		u.attrs = make(map[string]any)
	}
}

// Roles sets the user's roles (e.g. "DEVELOPER", "APP_MANAGER").
func (u *UserUpdate) Roles(roles ...string) *UserUpdate {
	u.ensure()
	u.attrs["roles"] = append([]string(nil), roles...)
	return u
}

// AllAppsVisible toggles whether the user can see every app in the team.
func (u *UserUpdate) AllAppsVisible(v bool) *UserUpdate {
	u.ensure()
	u.attrs["allAppsVisible"] = v
	return u
}

// ProvisioningAllowed toggles whether the user can manage certificates
// and provisioning profiles.
func (u *UserUpdate) ProvisioningAllowed(v bool) *UserUpdate {
	u.ensure()
	u.attrs["provisioningAllowed"] = v
	return u
}

// VisibleApps sets the explicit list of visible app IDs in the
// relationships.visibleApps payload (used when AllAppsVisible is false).
func (u *UserUpdate) VisibleApps(appIDs ...string) *UserUpdate {
	u.ensure()
	u.visibleAppIDs = append([]string(nil), appIDs...)
	u.hasVisibleApps = true
	return u
}

// Set applies an arbitrary attribute key/value pair.
func (u *UserUpdate) Set(key string, value any) *UserUpdate {
	u.ensure()
	u.attrs[key] = value
	return u
}

// IsEmpty reports whether any attribute or relationship change is pending.
func (u *UserUpdate) IsEmpty() bool {
	return u == nil || (len(u.attrs) == 0 && !u.hasVisibleApps)
}

// Update modifies the given user's roles and visibility.
func (s *UsersService) Update(ctx context.Context, id string, update *UserUpdate) (*User, error) {
	if isBlank(id) {
		return nil, &ClientError{Message: "Users.Update: id is required"}
	}
	if update == nil || update.IsEmpty() {
		return nil, &ClientError{Message: "Users.Update: update has no attribute changes"}
	}
	if rawRoles, hasRoles := update.attrs["roles"]; hasRoles {
		roles, ok := rawRoles.([]string)
		if !ok || len(roles) == 0 || hasEmptyID(roles) {
			return nil, &ClientError{Message: "Users.Update: Roles requires at least one non-empty role"}
		}
	}
	if update.hasVisibleApps && hasEmptyID(update.visibleAppIDs) {
		return nil, &ClientError{Message: "Users.Update: VisibleApps must not contain blank IDs"}
	}
	data := map[string]any{
		"type": "users",
		"id":   id,
	}
	if len(update.attrs) > 0 {
		data["attributes"] = update.attrs
	}
	if update.hasVisibleApps {
		data["relationships"] = map[string]any{
			"visibleApps": map[string]any{
				"data": buildIdentifiers("apps", update.visibleAppIDs),
			},
		}
	}
	body := map[string]any{"data": data}
	var doc Document[UserAttributes]
	if err := s.svc.do(ctx, "PATCH", buildPath("/v1/users", id), nil, body, &doc); err != nil {
		return nil, err
	}
	return doc.AsResource()
}

// Delete removes a user from the team.
func (s *UsersService) Delete(ctx context.Context, id string) error {
	if isBlank(id) {
		return &ClientError{Message: "Users.Delete: id is required"}
	}
	err := s.svc.do(ctx, "DELETE", buildPath("/v1/users", id), nil, nil, nil)
	return err
}
