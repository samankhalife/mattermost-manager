import { describe, expect, it, vi } from "vitest";
import {
  ChannelActionCoordinator,
  buildChannelPayload,
  channelActions,
  channelInternalNote,
  channelSyncError,
  channelStatusLabel,
  channelVisibilityLabel,
  emptyChannelForm,
  confirmedRemoteCreation,
} from "./management";

describe("managed channel frontend contract", () => {
  it("sends the internal note without a Mattermost purpose field", () => {
    expect(
      buildChannelPayload({
        team_id: 3,
        name: " devops ",
        display_name: " DevOps ",
        internal_note: " Internal only ",
        header: " Visible remotely ",
        visibility: "public",
      }),
    ).toEqual({
      team_id: 3,
      name: "devops",
      display_name: "DevOps",
      internal_note: "Internal only",
      header: "Visible remotely",
      visibility: "public",
    });
  });

  it("labels semantic visibility without treating unknown values as public", () => {
    expect(channelVisibilityLabel("public")).toBe("Public");
    expect(channelVisibilityLabel("private")).toBe("Private");
    expect(channelVisibilityLabel("O")).toBe("Unknown");
    expect(channelVisibilityLabel(undefined)).toBe("Unknown");
  });

  it("supports legacy purpose values as an internal-note fallback", () => {
    expect(channelInternalNote({ purpose: "legacy" })).toBe("legacy");
    expect(
      channelInternalNote({ internal_note: "new", purpose: "legacy" }),
    ).toBe("new");
  });

  it("confirms creation only with an active real Mattermost id", () => {
    expect(
      confirmedRemoteCreation({
        sync_status: "active",
        mattermost_channel_id: "channel-1",
      }),
    ).toBe(true);
    expect(
      confirmedRemoteCreation({
        sync_status: "active",
        mattermost_channel_id: "temp-1",
      }),
    ).toBe(false);
    expect(
      confirmedRemoteCreation({
        sync_status: "create_failed",
        mattermost_channel_id: "",
      }),
    ).toBe(false);
  });

  it("maps failed and stale channels to honest retry actions", () => {
    expect(channelStatusLabel({ sync_status: "create_failed" })).toBe(
      "Creation failed",
    );
    expect(
      channelStatusLabel({
        sync_status: "stale",
        mattermost_channel_id: "channel-1",
      }),
    ).toBe("Not available in Mattermost");
    expect(channelActions({ sync_status: "create_failed" })).toEqual([
      "retry-create",
      "delete-failed",
    ]);
    expect(channelActions({ sync_status: "sync_failed" })).toEqual(["sync"]);
    expect(
      channelActions({
        sync_status: "stale",
        mattermost_channel_id: "channel-1",
      }),
    ).toEqual([]);
    expect(
      channelActions({
        sync_status: "missing",
        mattermost_channel_id: "channel-1",
      }),
    ).toEqual([]);
    expect(
      channelActions({
        sync_status: "active",
        mattermost_channel_id: "channel-1",
      }),
    ).toEqual(["edit", "sync", "archive"]);
  });

  it("prefers the canonical backend sync error and supports legacy fallback", () => {
    expect(
      channelSyncError({ last_sync_error: "canonical", sync_error: "legacy" }),
    ).toBe("canonical");
    expect(channelSyncError({ sync_error: "legacy" })).toBe("legacy");
    expect(channelSyncError({})).toBe("");
  });

  it("returns a clean form so internal notes cannot leak between channels", () => {
    expect(emptyChannelForm()).toEqual({
      team_id: 0,
      name: "",
      display_name: "",
      internal_note: "",
      header: "",
      visibility: "public",
    });
  });

  it("prevents duplicate channel actions while pending", async () => {
    const coordinator = new ChannelActionCoordinator();
    let release: (() => void) | undefined;
    const task = vi.fn(
      () =>
        new Promise<void>((resolve) => {
          release = resolve;
        }),
    );
    const first = coordinator.run(4, "sync", task);
    await expect(coordinator.run(4, "sync", task)).resolves.toEqual({
      executed: false,
    });
    expect(coordinator.isPending(4, "sync")).toBe(true);
    release?.();
    await first;
    expect(task).toHaveBeenCalledTimes(1);
    expect(coordinator.isPending(4, "sync")).toBe(false);
  });
});
