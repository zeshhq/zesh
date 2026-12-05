import { useState, type FormEvent } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { AlertCircle } from "lucide-react";
import { adminApi } from "@/api/endpoints";
import { Button } from "@/components/ui/button";

export type ProviderKind = "github_app" | "github_pat" | "gemini" | "openai";

const PROVIDER_LABELS: Record<ProviderKind, string> = {
  gemini: "Gemini API Key",
  openai: "OpenAI API Key",
  github_app: "GitHub App",
  github_pat: "GitHub Personal Access Token",
};

export function CredentialForm({
  allowedProviders = ["gemini", "openai", "github_app", "github_pat"],
  defaultProvider,
  submitLabel = "Save Secret",
  onSuccess,
  onCancel,
}: {
  allowedProviders?: ProviderKind[];
  defaultProvider?: ProviderKind;
  submitLabel?: string;
  onSuccess?: () => void;
  onCancel?: () => void;
}) {
  const queryClient = useQueryClient();
  const initialProvider =
    defaultProvider && allowedProviders.includes(defaultProvider)
      ? defaultProvider
      : allowedProviders[0];

  const [provider, setProvider] = useState<ProviderKind>(initialProvider);
  const [name, setName] = useState("default");
  const [secret, setSecret] = useState("");
  const [appID, setAppID] = useState("");
  const [installationID, setInstallationID] = useState("");
  const [privateKeyPEM, setPrivateKeyPEM] = useState("");
  const [error, setError] = useState<string | null>(null);

  const createMutation = useMutation({
    mutationFn: () => {
      if (provider === "github_app") {
        return adminApi.createCredential({
          name: name.trim() || "default",
          provider,
          app_id: Number(appID),
          installation_id: Number(installationID),
          private_key_pem: privateKeyPEM,
        });
      }
      return adminApi.createCredential({
        name: name.trim() || "default",
        provider,
        secret,
      });
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["admin", "credentials"] });
      setSecret("");
      setPrivateKeyPEM("");
      setError(null);
      onSuccess?.();
    },
    onError: (err) => {
      setError(err instanceof Error ? err.message : "Failed to save credential");
    },
  });

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    setError(null);
    createMutation.mutate();
  };

  return (
    <form
      onSubmit={handleSubmit}
      className="space-y-3 rounded-lg border border-border-subtle bg-canvas p-4"
    >
      {error && (
        <div className="flex items-center gap-2 rounded border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-300">
          <AlertCircle className="h-3.5 w-3.5 shrink-0" />
          <span>{error}</span>
        </div>
      )}

      <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
        <div>
          <label className="mb-1 block text-xs font-medium text-slate-300">
            Provider
          </label>
          <select
            value={provider}
            onChange={(e) => setProvider(e.target.value as ProviderKind)}
            className="w-full rounded-lg border border-border-subtle bg-surface px-3 py-2 text-sm text-slate-100 focus:border-emerald-500 focus:outline-none"
          >
            {allowedProviders.map((p) => (
              <option key={p} value={p}>
                {PROVIDER_LABELS[p]}
              </option>
            ))}
          </select>
        </div>
        <div>
          <label className="mb-1 block text-xs font-medium text-slate-300">
            Name
          </label>
          <input
            type="text"
            value={name}
            onChange={(e) => setName(e.target.value)}
            className="w-full rounded-lg border border-border-subtle bg-surface px-3 py-2 font-mono text-sm text-slate-100 focus:border-emerald-500 focus:outline-none"
          />
        </div>
      </div>

      {provider === "github_app" ? (
        <div className="space-y-3">
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="mb-1 block text-xs font-medium text-slate-300">
                App ID
              </label>
              <input
                type="number"
                required
                value={appID}
                onChange={(e) => setAppID(e.target.value)}
                className="w-full rounded-lg border border-border-subtle bg-surface px-3 py-2 font-mono text-sm text-slate-100 focus:border-emerald-500 focus:outline-none"
              />
            </div>
            <div>
              <label className="mb-1 block text-xs font-medium text-slate-300">
                Installation ID
              </label>
              <input
                type="number"
                required
                value={installationID}
                onChange={(e) => setInstallationID(e.target.value)}
                className="w-full rounded-lg border border-border-subtle bg-surface px-3 py-2 font-mono text-sm text-slate-100 focus:border-emerald-500 focus:outline-none"
              />
            </div>
          </div>
          <div>
            <label className="mb-1 block text-xs font-medium text-slate-300">
              Private Key (PEM)
            </label>
            <textarea
              rows={4}
              required
              placeholder="-----BEGIN RSA PRIVATE KEY-----"
              value={privateKeyPEM}
              onChange={(e) => setPrivateKeyPEM(e.target.value)}
              className="w-full rounded-lg border border-border-subtle bg-surface px-3 py-2 font-mono text-xs text-slate-100 focus:border-emerald-500 focus:outline-none"
            />
          </div>
        </div>
      ) : (
        <div>
          <label className="mb-1 block text-xs font-medium text-slate-300">
            {provider === "github_pat" ? "Personal Access Token" : "API Key"}
          </label>
          <input
            type="password"
            required
            placeholder={
              provider === "github_pat" ? "ghp_... or github_pat_..." : "Paste API key"
            }
            value={secret}
            onChange={(e) => setSecret(e.target.value)}
            className="w-full rounded-lg border border-border-subtle bg-surface px-3 py-2 font-mono text-sm text-slate-100 focus:border-emerald-500 focus:outline-none"
          />
        </div>
      )}

      <div className="flex justify-end gap-2 pt-1">
        {onCancel && (
          <Button variant="secondary" size="sm" onClick={onCancel}>
            Cancel
          </Button>
        )}
        <Button type="submit" size="sm" disabled={createMutation.isPending}>
          {createMutation.isPending ? "Encrypting..." : submitLabel}
        </Button>
      </div>
    </form>
  );
}
