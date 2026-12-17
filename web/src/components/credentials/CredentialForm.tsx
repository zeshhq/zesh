import { useId, useState, type ChangeEvent, type FormEvent } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { AlertCircle, ChevronDown, ChevronRight, ExternalLink, Upload } from "lucide-react";
import { adminApi } from "@/api/endpoints";
import { Button } from "@/components/ui/button";

export type ProviderKind =
  | "github_app"
  | "github_pat"
  | "gemini"
  | "openai"
  | "anthropic";

const PROVIDER_LABELS: Record<ProviderKind, string> = {
  gemini: "Google Gemini API Key",
  openai: "OpenAI API Key",
  anthropic: "Anthropic Claude API Key",
  github_app: "GitHub App (Manual)",
  github_pat: "GitHub Personal Access Token",
};

const PROVIDER_KEY_LINKS: Partial<Record<ProviderKind, { label: string; href: string }>> = {
  gemini: {
    label: "Get Gemini key",
    href: "https://aistudio.google.com/apikey",
  },
  openai: {
    label: "Get OpenAI key",
    href: "https://platform.openai.com/api-keys",
  },
  anthropic: {
    label: "Get Anthropic key",
    href: "https://console.anthropic.com/settings/keys",
  },
  github_pat: {
    label: "Generate token on GitHub",
    href: "https://github.com/settings/tokens/new?description=Zesh+Engineering+Agent&scopes=repo",
  },
};

export function CredentialForm({
  allowedProviders = ["gemini", "openai", "anthropic", "github_pat", "github_app"],
  defaultProvider,
  submitLabel = "Save Credential",
  submitVariant = "primary",
  hideProviderSelect = false,
  onSuccess,
  onCancel,
}: {
  allowedProviders?: ProviderKind[];
  defaultProvider?: ProviderKind;
  submitLabel?: string;
  submitVariant?: "primary" | "secondary";
  hideProviderSelect?: boolean;
  onSuccess?: () => void;
  onCancel?: () => void;
}) {
  const uid = useId();
  const queryClient = useQueryClient();
  const initialProvider =
    defaultProvider && allowedProviders.includes(defaultProvider)
      ? defaultProvider
      : allowedProviders[0];

  const [provider, setProvider] = useState<ProviderKind>(initialProvider);
  const [name, setName] = useState("default");
  const [showAdvanced, setShowAdvanced] = useState(false);
  const [secret, setSecret] = useState("");
  const [appID, setAppID] = useState("");
  const [installationID, setInstallationID] = useState("");
  const [privateKeyPEM, setPrivateKeyPEM] = useState("");
  const [error, setError] = useState<string | null>(null);

  const activeProvider = hideProviderSelect ? initialProvider : provider;
  const keyLink = PROVIDER_KEY_LINKS[activeProvider];

  const createMutation = useMutation({
    mutationFn: () => {
      if (activeProvider === "github_app") {
        return adminApi.createCredential({
          name: name.trim() || "default",
          provider: activeProvider,
          app_id: Number(appID),
          installation_id: Number(installationID),
          private_key_pem: privateKeyPEM,
        });
      }
      return adminApi.createCredential({
        name: name.trim() || "default",
        provider: activeProvider,
        secret: secret.trim(),
      });
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["admin", "credentials"] });
      void queryClient.invalidateQueries({ queryKey: ["vcs"] });
      setSecret("");
      setPrivateKeyPEM("");
      setError(null);
      onSuccess?.();
    },
    onError: (err) => {
      setError(err instanceof Error ? err.message : "Failed to save credential");
    },
  });

  const handlePEMUpload = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    const text = await file.text();
    setPrivateKeyPEM(text);
  };

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    setError(null);
    createMutation.mutate();
  };

  return (
    <form
      onSubmit={handleSubmit}
      className="space-y-3.5 rounded-xl border border-border-subtle bg-canvas p-4"
    >
      {error && (
        <div className="flex items-center gap-2 rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-300">
          <AlertCircle className="h-3.5 w-3.5 shrink-0" />
          <span>{error}</span>
        </div>
      )}

      {!hideProviderSelect && (
        <div>
          <label
            htmlFor={`${uid}-provider`}
            className="mb-1.5 block text-xs font-medium text-slate-300"
          >
            Provider
          </label>
          <select
            id={`${uid}-provider`}
            value={provider}
            onChange={(e) => setProvider(e.target.value as ProviderKind)}
            className="h-10 w-full rounded-lg border border-border-subtle bg-surface px-3 text-sm text-slate-100 focus:border-emerald-500 focus:outline-none"
          >
            {allowedProviders.map((p) => (
              <option key={p} value={p}>
                {PROVIDER_LABELS[p]}
              </option>
            ))}
          </select>
        </div>
      )}

      {activeProvider === "github_app" ? (
        <div className="space-y-3">
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <label
                htmlFor={`${uid}-app-id`}
                className="mb-1.5 block text-xs font-medium text-slate-300"
              >
                App ID
              </label>
              <input
                id={`${uid}-app-id`}
                type="number"
                required
                placeholder="e.g. 987654"
                value={appID}
                onChange={(e) => setAppID(e.target.value)}
                className="h-10 w-full rounded-lg border border-border-subtle bg-surface px-3 font-mono text-sm text-slate-100 placeholder:text-slate-500 focus:border-emerald-500 focus:outline-none"
              />
            </div>
            <div>
              <label
                htmlFor={`${uid}-inst-id`}
                className="mb-1.5 block text-xs font-medium text-slate-300"
              >
                Installation ID
              </label>
              <input
                id={`${uid}-inst-id`}
                type="number"
                required
                placeholder="e.g. 54321098"
                value={installationID}
                onChange={(e) => setInstallationID(e.target.value)}
                className="h-10 w-full rounded-lg border border-border-subtle bg-surface px-3 font-mono text-sm text-slate-100 placeholder:text-slate-500 focus:border-emerald-500 focus:outline-none"
              />
            </div>
          </div>
          <div>
            <div className="mb-1.5 flex items-center justify-between gap-2">
              <label
                htmlFor={`${uid}-pem`}
                className="block text-xs font-medium text-slate-300"
              >
                Private Key (PEM)
              </label>
              <label className="inline-flex cursor-pointer items-center gap-1 text-xs font-medium text-emerald-400 hover:text-emerald-300">
                <Upload className="h-3 w-3" />
                Upload .pem file
                <input
                  type="file"
                  accept=".pem,.key,text/plain"
                  onChange={handlePEMUpload}
                  className="hidden"
                />
              </label>
            </div>
            <textarea
              id={`${uid}-pem`}
              rows={4}
              required
              placeholder="-----BEGIN RSA PRIVATE KEY-----"
              value={privateKeyPEM}
              onChange={(e) => setPrivateKeyPEM(e.target.value)}
              className="w-full rounded-lg border border-border-subtle bg-surface px-3 py-2 font-mono text-xs text-slate-100 placeholder:text-slate-500 focus:border-emerald-500 focus:outline-none"
            />
          </div>
        </div>
      ) : (
        <div>
          <div className="mb-1.5 flex items-center justify-between gap-2">
            <label
              htmlFor={`${uid}-secret`}
              className="block text-xs font-medium text-slate-300"
            >
              {activeProvider === "github_pat" ? "Personal Access Token" : "API Key"}
            </label>
            {keyLink && (
              <a
                href={keyLink.href}
                target="_blank"
                rel="noreferrer"
                className="inline-flex items-center gap-1 text-xs font-medium text-emerald-400 hover:text-emerald-300"
              >
                {keyLink.label}
                <ExternalLink className="h-3 w-3" />
              </a>
            )}
          </div>
          <input
            id={`${uid}-secret`}
            type="password"
            required
            placeholder={
              activeProvider === "github_pat"
                ? "ghp_... or github_pat_..."
                : "Paste your API key"
            }
            value={secret}
            onChange={(e) => setSecret(e.target.value)}
            className="h-10 w-full rounded-lg border border-border-subtle bg-surface px-3 font-mono text-sm text-slate-100 placeholder:text-slate-500 focus:border-emerald-500 focus:outline-none"
          />
          {activeProvider === "github_pat" && (
            <p className="mt-1.5 text-[11px] text-slate-400">
              Requires <code className="text-slate-300">repo</code> scope (or fine-grained Contents, Pull requests, and Issues read/write).
            </p>
          )}
        </div>
      )}

      <div>
        <button
          type="button"
          onClick={() => setShowAdvanced((v) => !v)}
          className="inline-flex cursor-pointer items-center gap-1 text-[11px] text-slate-500 hover:text-slate-300"
        >
          {showAdvanced ? (
            <ChevronDown className="h-3 w-3" />
          ) : (
            <ChevronRight className="h-3 w-3" />
          )}
          Advanced (credential label)
        </button>
        {showAdvanced && (
          <div className="mt-2">
            <label
              htmlFor={`${uid}-name`}
              className="mb-1 block text-xs font-medium text-slate-400"
            >
              Credential Name
            </label>
            <input
              id={`${uid}-name`}
              type="text"
              value={name}
              onChange={(e) => setName(e.target.value)}
              className="h-9 w-full rounded-lg border border-border-subtle bg-surface px-3 font-mono text-xs text-slate-100 focus:border-emerald-500 focus:outline-none"
            />
          </div>
        )}
      </div>

      <div className="flex justify-end gap-2 pt-1">
        {onCancel && (
          <Button type="button" variant="secondary" size="sm" onClick={onCancel}>
            Cancel
          </Button>
        )}
        <Button
          type="submit"
          variant={submitVariant}
          size="sm"
          disabled={createMutation.isPending}
        >
          {createMutation.isPending ? "Saving..." : submitLabel}
        </Button>
      </div>
    </form>
  );
}
