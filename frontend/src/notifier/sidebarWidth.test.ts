import { describe, expect, it, vi } from "vitest";
import {
  clampConversationSidebarWidth,
  conversationSidebarDefaultWidth,
  conversationSidebarMaxWidth,
  conversationSidebarMinWidth,
  conversationSidebarWidthKey,
  loadConversationSidebarWidth,
  saveConversationSidebarWidth,
} from "./sidebarWidth";

describe("conversation sidebar width", () => {
  it("clamps widths to the supported range", () => {
    expect(clampConversationSidebarWidth(100)).toBe(
      conversationSidebarMinWidth,
    );
    expect(clampConversationSidebarWidth(900)).toBe(
      conversationSidebarMaxWidth,
    );
    expect(clampConversationSidebarWidth(403.6)).toBe(404);
    expect(clampConversationSidebarWidth(Number.NaN)).toBe(
      conversationSidebarDefaultWidth,
    );
  });

  it("loads valid persisted widths and falls back safely", () => {
    expect(loadConversationSidebarWidth({ getItem: () => "430" })).toBe(430);
    expect(loadConversationSidebarWidth({ getItem: () => "invalid" })).toBe(
      conversationSidebarDefaultWidth,
    );
    expect(loadConversationSidebarWidth(undefined)).toBe(
      conversationSidebarDefaultWidth,
    );
  });

  it("persists the clamped width under a versioned key", () => {
    const setItem = vi.fn();
    expect(saveConversationSidebarWidth(999, { setItem })).toBe(
      conversationSidebarMaxWidth,
    );
    expect(setItem).toHaveBeenCalledWith(
      conversationSidebarWidthKey,
      String(conversationSidebarMaxWidth),
    );
  });
});
