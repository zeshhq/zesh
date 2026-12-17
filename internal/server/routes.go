package server

import (
	"net/http"

	"github.com/zeshhq/zesh/internal/auth"
	"github.com/zeshhq/zesh/web"
)

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("GET /ready", s.handleReady)

	api := NewRouteGroup(mux, "/api/v1")

	api.HandleFunc("GET /auth/providers", s.authH.HandleProviders)
	api.HandleFunc("GET /auth/github/login", s.authH.HandleGitHubLogin)
	api.HandleFunc("GET /auth/github/callback", s.authH.HandleGitHubCallback)
	api.HandleFunc("POST /auth/dev/login", s.authH.HandleDevLogin)
	api.HandleFunc("POST /auth/logout", s.authH.HandleLogout)
	api.HandleFunc("POST /webhooks/github", s.webhookH.HandleGitHub)
	api.HandleFunc("GET /vcs/github/manifest/callback", s.vcsH.ManifestCallback)
	api.HandleFunc("GET /vcs/github/install/callback", s.vcsH.InstallCallback)

	authed := api.Group("", s.authMW.RequireAuth)
	authed.HandleFunc("GET /auth/me", s.authH.HandleMe)

	authed.HandleFunc("GET /vcs/status", s.vcsH.Status, s.authMW.RequireRole(auth.RoleViewer))
	authed.HandleFunc("GET /vcs/repositories", s.vcsH.ListRepositories, s.authMW.RequireRole(auth.RoleViewer))
	authed.HandleFunc("GET /vcs/repositories/{owner}/{repo}/branches", s.vcsH.ListBranches, s.authMW.RequireRole(auth.RoleViewer))
	authed.HandleFunc("GET /vcs/repositories/{owner}/{repo}/issues", s.vcsH.ListIssues, s.authMW.RequireRole(auth.RoleViewer))

	authed.HandleFunc("POST /tasks", s.taskH.Create, s.authMW.RequireRole(auth.RoleMember))
	authed.HandleFunc("GET /tasks", s.taskH.List, s.authMW.RequireRole(auth.RoleViewer))
	authed.HandleFunc("GET /tasks/{id}", s.taskH.Get, s.authMW.RequireRole(auth.RoleViewer))
	authed.HandleFunc("DELETE /tasks/{id}", s.taskH.Delete, s.authMW.RequireRole(auth.RoleMember))

	authed.HandleFunc("GET /executions", s.execH.List, s.authMW.RequireRole(auth.RoleViewer))
	authed.HandleFunc("GET /executions/{id}", s.execH.Get, s.authMW.RequireRole(auth.RoleViewer))
	authed.HandleFunc("POST /executions/{id}/cancel", s.execH.Cancel, s.authMW.RequireRole(auth.RoleMember))
	authed.HandleFunc("POST /executions/{id}/retry", s.execH.Retry, s.authMW.RequireRole(auth.RoleMember))
	authed.HandleFunc("GET /executions/{id}/events", s.execH.StreamEvents, s.authMW.RequireRole(auth.RoleViewer))
	authed.HandleFunc("GET /artifacts/{id}", s.execH.GetArtifact, s.authMW.RequireRole(auth.RoleViewer))

	admin := authed.Group("", s.authMW.RequireRole(auth.RoleAdmin))
	admin.HandleFunc("GET /credentials", s.credH.List)
	admin.HandleFunc("POST /credentials", s.credH.Create)
	admin.HandleFunc("DELETE /credentials/{id}", s.credH.Delete)
	admin.HandleFunc("GET /vcs/github/manifest-config", s.vcsH.ManifestConfig)
	admin.HandleFunc("GET /users", s.orgH.ListUsers)
	admin.HandleFunc("GET /settings", s.orgH.GetSettings)

	authed.HandleFunc("PATCH /users/{id}/role", s.orgH.UpdateUserRole, s.authMW.RequireRole(auth.RoleOwner))

	distFS, err := web.DistFS()
	if err != nil {
		panic("server: failed to load embedded web bundle: " + err.Error())
	}
	mux.Handle("/", newSPAHandler(distFS))

	return Recoverer(RequestLogger(CORS(s.cfg.AllowedOrigins)(mux)))
}
