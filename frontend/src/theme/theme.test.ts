import { beforeEach, describe, expect, it, vi } from "vitest";
import { applyTheme, getStoredTheme, resolveTheme } from "./theme";

describe("theme preference", () => {
  beforeEach(() => {
    localStorage.clear();
    document.documentElement.removeAttribute("data-theme");
    vi.restoreAllMocks();
  });
  it("defaults to system and persists explicit themes", () => {
    expect(getStoredTheme()).toBe("system");
    applyTheme("dark");
    expect(localStorage.getItem("mattermost-manager.theme")).toBe("dark");
    expect(document.documentElement.dataset.theme).toBe("dark");
  });
  it("resolves system from the media preference", () => {
    vi.stubGlobal(
      "matchMedia",
      vi
        .fn()
        .mockReturnValue({
          matches: true,
          addEventListener: vi.fn(),
          removeEventListener: vi.fn(),
        }),
    );
    expect(resolveTheme("system")).toBe("dark");
  });
});
