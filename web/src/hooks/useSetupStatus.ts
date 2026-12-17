import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { adminApi, tasksApi } from "@/api/endpoints";
import type { CredentialSummaryDTO, InstanceSettingsDTO } from "@/api/types";
import { useAuth } from "@/components/layout/AuthContext";

const DISMISSED_KEY = "zesh.onboarding.dismissed";

export interface SetupProgress {
  hasGitHub: boolean;
  hasAIProvider: boolean;
  hasFirstTask: boolean;
  isComplete: boolean;
  completedCount: number;
}

export function deriveSetupProgress(
  credentials: CredentialSummaryDTO[],
  settings: InstanceSettingsDTO | undefined,
  taskCount: number,
): SetupProgress {
  const hasGitHub = credentials.some(
    (c) => c.provider === "github_app" || c.provider === "github_pat",
  );
  const hasAIProvider =
    credentials.some(
      (c) =>
        c.provider === "gemini" ||
        c.provider === "openai" ||
        c.provider === "anthropic",
    ) || Boolean(settings?.agent_api_key_configured);
  const hasFirstTask = taskCount > 0;
  const completedCount = [hasGitHub, hasAIProvider, hasFirstTask].filter(Boolean).length;

  return {
    hasGitHub,
    hasAIProvider,
    hasFirstTask,
    isComplete: hasGitHub && hasAIProvider && hasFirstTask,
    completedCount,
  };
}

export function useSetupStatus() {
  const { user } = useAuth();
  const isAdmin = user?.role === "owner" || user?.role === "admin";

  const [dismissed, setDismissed] = useState<boolean>(() => {
    try {
      return window.localStorage.getItem(DISMISSED_KEY) === "true";
    } catch {
      return false;
    }
  });

  const credsQuery = useQuery({
    queryKey: ["admin", "credentials"],
    queryFn: () => adminApi.listCredentials(),
    enabled: isAdmin,
  });

  const settingsQuery = useQuery({
    queryKey: ["admin", "settings"],
    queryFn: () => adminApi.getSettings(),
    enabled: isAdmin,
  });

  const tasksQuery = useQuery({
    queryKey: ["tasks", { mine: false, setupCheck: true }],
    queryFn: () => tasksApi.list({ limit: 1 }),
    enabled: Boolean(user),
  });

  const progress = deriveSetupProgress(
    credsQuery.data?.credentials ?? [],
    settingsQuery.data?.settings,
    tasksQuery.data?.tasks.length ?? 0,
  );

  const dismiss = () => {
    setDismissed(true);
    try {
      window.localStorage.setItem(DISMISSED_KEY, "true");
    } catch {
      // Ignore storage errors in restricted environments.
    }
  };

  const resetDismiss = () => {
    setDismissed(false);
    try {
      window.localStorage.removeItem(DISMISSED_KEY);
    } catch {
      // Ignore storage errors in restricted environments.
    }
  };

  return {
    isAdmin,
    isLoading:
      (isAdmin && (credsQuery.isLoading || settingsQuery.isLoading)) ||
      tasksQuery.isLoading,
    ...progress,
    dismissed,
    dismiss,
    resetDismiss,
  };
}
