// Package api implements the HTTP API handlers for the forge-operator REST API.
package api

import (
	"context"
	"encoding/json"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	openapi "forgejo.metapatrol.local/platform/forge-operator/api"
	forgev1alpha1 "forgejo.metapatrol.local/platform/forge-operator/api/v1alpha1"
)

const defaultLimit = 50

// Handler implements openapi.ServerInterface, serving forge resources from Kubernetes.
type Handler struct {
	client client.Client
}

// NewHandler creates a new Handler backed by the given Kubernetes client.
func NewHandler(c client.Client) *Handler {
	return &Handler{client: c}
}

// writeJSON writes v as a JSON response with the given status code.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeNotFound writes a 404 JSON response.
func writeNotFound(w http.ResponseWriter, name string) {
	writeJSON(w, http.StatusNotFound, openapi.ErrorResponse{
		Message: "not found: " + name,
	})
}

// writeInternalError writes a 500 JSON response.
func writeInternalError(w http.ResponseWriter, err error) {
	writeJSON(w, http.StatusInternalServerError, openapi.ErrorResponse{
		Message: err.Error(),
	})
}

// listOptions builds controller-runtime ListOptions from cursor and limit params.
func listOptions(cursor *string, limit *int) []client.ListOption {
	opts := []client.ListOption{}
	if cursor != nil && *cursor != "" {
		opts = append(opts, client.Continue(*cursor))
	}
	lim := defaultLimit
	if limit != nil && *limit > 0 {
		lim = *limit
	}
	opts = append(opts, client.Limit(int64(lim)))
	return opts
}

// nextCursor extracts the continue token from a K8s list (nil if last page).
func nextCursor(continueToken string) *string {
	if continueToken == "" {
		return nil
	}
	return &continueToken
}

// --- Health / Meta ----------------------------------------------------------------

func (h *Handler) Healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, openapi.HealthResponse{Status: "ok"})
}

func (h *Handler) Version(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, openapi.VersionInfo{})
}

// --- Forgejo ---------------------------------------------------------------------

func (h *Handler) ListForgejos(w http.ResponseWriter, r *http.Request, params openapi.ListForgejosParams) {
	var list forgev1alpha1.ForgejoList
	if err := h.client.List(context.Background(), &list, listOptions(params.Cursor, params.Limit)...); err != nil {
		writeInternalError(w, err)
		return
	}
	items := make([]openapi.Forgejo, 0, len(list.Items))
	for i := range list.Items {
		items = append(items, mapForgejo(&list.Items[i]))
	}
	writeJSON(w, http.StatusOK, openapi.ForgejoList{
		Items: items,
		Meta:  openapi.ListMeta{NextCursor: nextCursor(list.Continue)},
	})
}

func (h *Handler) GetForgejo(w http.ResponseWriter, r *http.Request, name openapi.Name) {
	var obj forgev1alpha1.Forgejo
	if err := h.client.Get(context.Background(), client.ObjectKey{Name: name}, &obj); err != nil {
		writeNotFound(w, name)
		return
	}
	writeJSON(w, http.StatusOK, mapForgejo(&obj))
}

func mapForgejo(o *forgev1alpha1.Forgejo) openapi.Forgejo {
	return openapi.Forgejo{
		Name: o.Name,
		Spec: openapi.ForgejoSpec{
			Forgejo: openapi.ServiceConfig{Url: o.Spec.Forgejo.URL, Insecure: &o.Spec.Forgejo.Insecure},
		},
		Status: mapResourceStatus(o.Status.Phase, o.Status.LastSyncedAt),
	}
}

// --- Organization -----------------------------------------------------------

func (h *Handler) ListOrganizations(w http.ResponseWriter, r *http.Request, params openapi.ListOrganizationsParams) {
	var list forgev1alpha1.OrganizationList
	if err := h.client.List(context.Background(), &list, listOptions(params.Cursor, params.Limit)...); err != nil {
		writeInternalError(w, err)
		return
	}
	items := make([]openapi.Organization, 0, len(list.Items))
	for i := range list.Items {
		items = append(items, mapOrganization(&list.Items[i]))
	}
	writeJSON(w, http.StatusOK, openapi.OrganizationList{
		Items: items,
		Meta:  openapi.ListMeta{NextCursor: nextCursor(list.Continue)},
	})
}

func (h *Handler) GetOrganization(w http.ResponseWriter, r *http.Request, name openapi.Name) {
	var obj forgev1alpha1.Organization
	if err := h.client.Get(context.Background(), client.ObjectKey{Name: name}, &obj); err != nil {
		writeNotFound(w, name)
		return
	}
	writeJSON(w, http.StatusOK, mapOrganization(&obj))
}

func mapOrganization(o *forgev1alpha1.Organization) openapi.Organization {
	vis := openapi.OrganizationSpecVisibility(o.Spec.Visibility)
	return openapi.Organization{
		Name:   o.Name,
		Spec:   openapi.OrganizationSpec{DisplayName: &o.Spec.DisplayName, Visibility: &vis},
		Status: mapResourceStatus(o.Status.Phase, o.Status.LastSyncedAt),
	}
}

// --- Repository -------------------------------------------------------------

func (h *Handler) ListForgeRepositories(w http.ResponseWriter, r *http.Request, params openapi.ListForgeRepositoriesParams) {
	var list forgev1alpha1.RepositoryList
	if err := h.client.List(context.Background(), &list, listOptions(params.Cursor, params.Limit)...); err != nil {
		writeInternalError(w, err)
		return
	}
	items := make([]openapi.Repository, 0, len(list.Items))
	for i := range list.Items {
		items = append(items, mapRepository(&list.Items[i]))
	}
	writeJSON(w, http.StatusOK, openapi.RepositoryList{
		Items: items,
		Meta:  openapi.ListMeta{NextCursor: nextCursor(list.Continue)},
	})
}

func (h *Handler) GetRepository(w http.ResponseWriter, r *http.Request, name openapi.Name) {
	var obj forgev1alpha1.Repository
	if err := h.client.Get(context.Background(), client.ObjectKey{Name: name}, &obj); err != nil {
		writeNotFound(w, name)
		return
	}
	writeJSON(w, http.StatusOK, mapRepository(&obj))
}

func mapRepository(o *forgev1alpha1.Repository) openapi.Repository {
	htmlURL := o.Status.HTMLURL
	phase := openapi.RepositoryStatusPhase(o.Status.Phase)
	return openapi.Repository{
		Name: o.Name,
		Spec: openapi.RepositorySpec{
			Organization: o.Spec.OwnerRef.Name,
			Description:  &o.Spec.Description,
			Private:      &o.Spec.Private,
		},
		Status: &openapi.RepositoryStatus{
			Phase:   &phase,
			HtmlURL: &htmlURL,
		},
	}
}

// --- Team -------------------------------------------------------------------

func (h *Handler) ListTeams(w http.ResponseWriter, r *http.Request, params openapi.ListTeamsParams) {
	var list forgev1alpha1.TeamList
	if err := h.client.List(context.Background(), &list, listOptions(params.Cursor, params.Limit)...); err != nil {
		writeInternalError(w, err)
		return
	}
	items := make([]openapi.Team, 0, len(list.Items))
	for i := range list.Items {
		items = append(items, mapTeam(&list.Items[i]))
	}
	writeJSON(w, http.StatusOK, openapi.TeamList{
		Items: items,
		Meta:  openapi.ListMeta{NextCursor: nextCursor(list.Continue)},
	})
}

func (h *Handler) GetTeam(w http.ResponseWriter, r *http.Request, name openapi.Name) {
	var obj forgev1alpha1.Team
	if err := h.client.Get(context.Background(), client.ObjectKey{Name: name}, &obj); err != nil {
		writeNotFound(w, name)
		return
	}
	writeJSON(w, http.StatusOK, mapTeam(&obj))
}

func mapTeam(o *forgev1alpha1.Team) openapi.Team {
	perm := openapi.TeamSpecPermission(o.Spec.Permission)
	return openapi.Team{
		Name: o.Name,
		Spec: openapi.TeamSpec{
			Organization: o.Spec.OrganizationRef,
			Permission:   perm,
		},
		Status: mapResourceStatus(o.Status.Phase, o.Status.LastSyncedAt),
	}
}

// --- User ----------------------------------------------------------------

func (h *Handler) ListUsers(w http.ResponseWriter, r *http.Request, params openapi.ListUsersParams) {
	var list forgev1alpha1.UserList
	if err := h.client.List(context.Background(), &list, listOptions(params.Cursor, params.Limit)...); err != nil {
		writeInternalError(w, err)
		return
	}
	items := make([]openapi.User, 0, len(list.Items))
	for i := range list.Items {
		items = append(items, mapUser(&list.Items[i]))
	}
	writeJSON(w, http.StatusOK, openapi.UserList{
		Items: items,
		Meta:  openapi.ListMeta{NextCursor: nextCursor(list.Continue)},
	})
}

func (h *Handler) GetUser(w http.ResponseWriter, r *http.Request, name openapi.Name) {
	var obj forgev1alpha1.User
	if err := h.client.Get(context.Background(), client.ObjectKey{Name: name}, &obj); err != nil {
		writeNotFound(w, name)
		return
	}
	writeJSON(w, http.StatusOK, mapUser(&obj))
}

func mapUser(o *forgev1alpha1.User) openapi.User {
	phase := openapi.UserStatusPhase(o.Status.Phase)
	return openapi.User{
		Name: o.Name,
		Spec: openapi.UserSpec{
			Username:       o.Spec.Username,
			Email:          openapi_types.Email(o.Spec.Email),
			FullName:       &o.Spec.FullName,
			SshPublicKey:   &o.Spec.SSHPublicKey,
			ServiceAccount: &o.Spec.ServiceAccount,
		},
		Status: &openapi.UserStatus{
			Phase:            &phase,
			ForgeUserCreated: &o.Status.ForgeUserCreated,
		},
	}
}

// --- Membership ------------------------------------------------------------------

func (h *Handler) ListMemberships(w http.ResponseWriter, r *http.Request, params openapi.ListMembershipsParams) {
	var list forgev1alpha1.MembershipList
	if err := h.client.List(context.Background(), &list, listOptions(params.Cursor, params.Limit)...); err != nil {
		writeInternalError(w, err)
		return
	}
	items := make([]openapi.Membership, 0, len(list.Items))
	for i := range list.Items {
		items = append(items, mapMembership(&list.Items[i]))
	}
	writeJSON(w, http.StatusOK, openapi.MembershipList{
		Items: items,
		Meta:  openapi.ListMeta{NextCursor: nextCursor(list.Continue)},
	})
}

func (h *Handler) GetMembership(w http.ResponseWriter, r *http.Request, name openapi.Name) {
	var obj forgev1alpha1.Membership
	if err := h.client.Get(context.Background(), client.ObjectKey{Name: name}, &obj); err != nil {
		writeNotFound(w, name)
		return
	}
	writeJSON(w, http.StatusOK, mapMembership(&obj))
}

func mapMembership(o *forgev1alpha1.Membership) openapi.Membership {
	phase := openapi.MembershipStatusPhase(o.Status.Phase)
	return openapi.Membership{
		Name: o.Name,
		Spec: openapi.MembershipSpec{
			UserRef:      o.Spec.UserRef,
			Organization: o.Spec.OrganizationRef,
			Team:         &o.Spec.Team,
		},
		Status: &openapi.MembershipStatus{
			Phase: &phase,
		},
	}
}

// --- helpers ---------------------------------------------------------------------

func mapResourceStatus(phase string, lastSyncedAt interface{}) *openapi.ResourceStatus {
	p := openapi.ResourceStatusPhase(phase)
	return &openapi.ResourceStatus{Phase: &p}
}
