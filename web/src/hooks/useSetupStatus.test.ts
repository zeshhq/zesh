import { describe, expect, it } from "vitest";
import type { CredentialSummaryDTO, InstanceSettingsDTO } from "@/api/types";
import { deriveSetupProgress } from "./useSetupStatus";

const baseSettings: InstanceSettingsDTO = {
  app_env: "development",
  agent_provider: "gemini",
  agent_model: "gemini-3.8-flash",
  agent_max_iterations: 25,
  sandbox_runner_image: "zesh/runner-base:latest",
  workflow_verify_command: "",
  workflow_draft_pr: true,
  agent_api_key_configured: false,
  github_oauth_configured: false,
  dev_auth_enabled: true,
};

function makeCred(provider: string): CredentialSummaryDTO {
  return {
    id: `cred-${provider}`,
    name: "default",
    provider,
    created_at: "2026-12-05T10:00:00Z",
    updated_at: "2026-12-05T10:00:00Z",
  };
}

describe("deriveSetupProgress", () => {
  it("reports 0/3 when nothing is configured", () => {
    const res = deriveSetupProgress([], baseSettings, 0);
    expect(res).toEqual({
      hasGitHub: false,
      hasAIProvider: false,
      hasFirstTask: false,
      isComplete: false,
      completedCount: 0,
    });
  });

  it("recognizes environment-configured AI key and GitHub PAT", () => {
    const res = deriveSetupProgress(
      [makeCred("github_pat")],
      { ...baseSettings, agent_api_key_configured: true },
      0,
    );
    expect(res.hasGitHub).toBe(true);
    expect(res.hasAIProvider).toBe(true);
    expect(res.hasFirstTask).toBe(false);
    expect(res.isComplete).toBe(false);
    expect(res.completedCount).toBe(2);
  });

  it("marks setup complete once GitHub, AI provider, and first task exist", () => {
    const res = deriveSetupProgress(
      [makeCred("github_app"), makeCred("gemini")],
      baseSettings,
      1,
    );
    expect(res.isComplete).toBe(true);
    expect(res.completedCount).toBe(3);
  });
});
