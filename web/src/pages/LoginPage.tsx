import { useEffect, useState, type FormEvent } from "react";
import { Navigate, useNavigate } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { AlertCircle, ChevronDown, Terminal } from "lucide-react";
import { authApi } from "@/api/endpoints";
import type { UserRole } from "@/api/types";
import { useAuth } from "@/components/layout/AuthContext";
import { Button } from "@/components/ui/button";

export function LoginPage() {
  const { user, isLoading, devLogin } = useAuth();
  const navigate = useNavigate();

  const providersQuery = useQuery({
    queryKey: ["auth", "providers"],
    queryFn: () => authApi.providers(),
    retry: false,
  });

  const githubConfigured = providersQuery.data?.github_oauth_configured ?? false;
  const devAuthEnabled = providersQuery.data?.dev_auth_enabled ?? false;

  const [showDevOptions, setShowDevOptions] = useState(false);
  const [login, setLogin] = useState("dev-owner");
  const [email, setEmail] = useState("dev-owner@localhost");
  const [role, setRole] = useState<UserRole>("owner");
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    if (providersQuery.data && !providersQuery.data.github_oauth_configured && providersQuery.data.dev_auth_enabled) {
      setShowDevOptions(false);
    }
  }, [providersQuery.data]);

  if (!isLoading && user) {
    return <Navigate to="/" replace />;
  }

  const handleDevSubmit = async (e?: FormEvent) => {
    e?.preventDefault();
    setError(null);
    setSubmitting(true);
    try {
      await devLogin({
        github_login: login.trim() || "dev-owner",
        email: email.trim() || undefined,
        role,
      });
      navigate("/", { replace: true });
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to sign in");
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="flex min-h-screen items-center justify-center bg-canvas bg-[radial-gradient(ellipse_at_top,_rgba(34,197,94,0.09),_transparent_55%)] p-6">
      <div className="w-full max-w-md space-y-6 rounded-2xl border border-border-subtle bg-surface p-8 shadow-2xl">
        <div className="space-y-2">
          <div className="flex items-center gap-3">
            <div className="flex h-10 w-10 items-center justify-center rounded-xl border border-emerald-500/30 bg-emerald-500/15 text-emerald-400">
              <Terminal className="h-5 w-5" />
            </div>
            <div>
              <h1 className="text-lg font-semibold tracking-tight text-white">
                Welcome to Zesh
              </h1>
              <p className="text-xs text-slate-400">
                Autonomous engineering tasks to pull requests
              </p>
            </div>
          </div>
        </div>

        {error && (
          <div className="flex items-center gap-2 rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-300">
            <AlertCircle className="h-3.5 w-3.5 shrink-0" />
            <span>{error}</span>
          </div>
        )}

        {githubConfigured ? (
          <a
            href="/api/v1/auth/github/login"
            className="flex w-full items-center justify-center gap-2.5 rounded-lg bg-white px-4 py-2.5 text-sm font-semibold text-slate-950 transition-colors hover:bg-slate-200"
          >
            <svg className="h-4 w-4" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
              <path
                fillRule="evenodd"
                clipRule="evenodd"
                d="M12 2C6.477 2 2 6.484 2 12.017c0 4.425 2.865 8.18 6.839 9.504.5.092.682-.217.682-.483 0-.237-.008-.868-.013-1.703-2.782.605-3.369-1.343-3.369-1.343-.454-1.158-1.11-1.466-1.11-1.466-.908-.62.069-.608.069-.608 1.003.07 1.53 1.032 1.53 1.032.892 1.53 2.341 1.088 2.91.832.092-.647.35-1.088.636-1.338-2.22-.253-4.555-1.113-4.555-4.951 0-1.093.39-1.988 1.029-2.688-.103-.253-.446-1.272.098-2.65 0 0 .84-.27 2.75 1.026A9.564 9.564 0 0112 6.844c.85.004 1.705.115 2.504.337 1.909-1.296 2.747-1.027 2.747-1.027.546 1.379.202 2.398.1 2.651.64.7 1.028 1.595 1.028 2.688 0 3.848-2.339 4.695-4.566 4.943.359.309.678.92.678 1.855 0 1.338-.012 2.419-.012 2.747 0 .268.18.58.688.482A10.019 10.019 0 0022 12.017C22 6.484 17.522 2 12 2z"
              />
            </svg>
            Continue with GitHub
          </a>
        ) : devAuthEnabled ? (
          <div className="space-y-3">
            <Button
              type="button"
              disabled={submitting}
              onClick={() => void handleDevSubmit()}
              className="w-full py-2.5"
            >
              {submitting ? "Signing in..." : "Continue to Local Workspace"}
            </Button>
            <p className="text-center text-[11px] text-slate-400">
              Running in local development mode. You can connect GitHub inside the workspace.
            </p>
          </div>
        ) : (
          <div className="rounded-lg border border-amber-500/30 bg-amber-500/10 p-3.5 text-xs text-amber-200">
            GitHub OAuth is not configured on this instance. Set{" "}
            <code className="text-amber-100">GITHUB_CLIENT_ID</code> and{" "}
            <code className="text-amber-100">GITHUB_CLIENT_SECRET</code> to enable sign-in.
          </div>
        )}

        {devAuthEnabled && (
          <div className="border-t border-border-subtle pt-4">
            <button
              type="button"
              onClick={() => setShowDevOptions((v) => !v)}
              className="flex w-full cursor-pointer items-center justify-center gap-1.5 text-xs text-slate-400 transition-colors hover:text-slate-200"
            >
              <span>
                {githubConfigured
                  ? "Use local dev session"
                  : "Customize local dev identity"}
              </span>
              <ChevronDown
                className={`h-3.5 w-3.5 transition-transform ${
                  showDevOptions ? "rotate-180" : ""
                }`}
              />
            </button>

            {showDevOptions && (
              <form onSubmit={handleDevSubmit} className="mt-4 space-y-3">
                <div>
                  <label
                    htmlFor="dev-login"
                    className="mb-1 block text-xs font-medium text-slate-300"
                  >
                    Handle
                  </label>
                  <input
                    id="dev-login"
                    type="text"
                    value={login}
                    onChange={(e) => setLogin(e.target.value)}
                    className="h-9 w-full rounded-lg border border-border-subtle bg-canvas px-3 text-sm text-slate-100 focus:border-emerald-500 focus:outline-none"
                  />
                </div>

                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                  <div>
                    <label
                      htmlFor="dev-email"
                      className="mb-1 block text-xs font-medium text-slate-300"
                    >
                      Email
                    </label>
                    <input
                      id="dev-email"
                      type="email"
                      value={email}
                      onChange={(e) => setEmail(e.target.value)}
                      className="h-9 w-full rounded-lg border border-border-subtle bg-canvas px-3 text-sm text-slate-100 focus:border-emerald-500 focus:outline-none"
                    />
                  </div>

                  <div>
                    <label
                      htmlFor="dev-role"
                      className="mb-1 block text-xs font-medium text-slate-300"
                    >
                      Role
                    </label>
                    <select
                      id="dev-role"
                      value={role}
                      onChange={(e) => setRole(e.target.value as UserRole)}
                      className="h-9 w-full rounded-lg border border-border-subtle bg-canvas px-3 text-sm text-slate-100 focus:border-emerald-500 focus:outline-none"
                    >
                      <option value="owner">owner</option>
                      <option value="admin">admin</option>
                      <option value="member">member</option>
                      <option value="viewer">viewer</option>
                    </select>
                  </div>
                </div>

                <Button
                  type="submit"
                  disabled={submitting}
                  variant="secondary"
                  className="w-full"
                >
                  {submitting ? "Signing in..." : "Sign in as " + (login.trim() || "dev-owner")}
                </Button>
              </form>
            )}
          </div>
        )}
      </div>
    </div>
  );
}
