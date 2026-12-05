import { describe, expect, it, vi } from "vitest";
import { HttpError } from "../api/client";
import {
  classifyContextLoadError,
  copyContextValue,
  displayValue,
  fallbackNotifierContext,
  normalizeNotifierContext,
  normalizeRecentThreads,
  ContextRequestEpoch,
  MutationCoordinator,
  ConfirmationActionCoordinator,
  shouldLoadRecent,
} from "./context";
import type { NotifierRow } from "./types";

const row: NotifierRow = {
  id: 42,
  sender_name: "Sam",
  sender_username: "sam",
  team_name: "Core",
  channel_name: "support",
  message: "Root message",
  posted_at: "2026-01-01T08:00:00Z",
  assigned_to: "Agent A",
  acknowledged_by: "Lead",
  product: "Cloud",
  tag: "Incident",
  new_messages_count: 2,
  comments_count: 3,
  is_read: false,
  workflow_status: "active",
};

describe("notifier context helpers", () => {
  it("builds a complete safe fallback from the selected row", () => {
    expect(fallbackNotifierContext(row)).toMatchObject({
      thread: {
        notification_id: 42,
        message: "Root message",
      },
      user: { display_name: "Sam", username: "sam" },
      team: { name: "Core" },
      channel: { name: "support" },
    });
  });

  it("merges independently loaded context without losing fallback fields", () => {
    expect(
      normalizeNotifierContext(row, {
        thread: { notification_id: 42, message: "Loaded message" },
        user: { username: "loaded", email: "sam@example.com" },
      }),
    ).toMatchObject({
      thread: { message: "Loaded message" },
      user: {
        username: "loaded",
        email: "sam@example.com",
      },
    });
  });

  it("preserves exact backend context field names", () => {
    const result = normalizeNotifierContext(row, {
      thread: { notification_id: 42, customer_posts_count: 8 },
      team: {
        members_count: 120,
        channels: [
          { name: "town-square", display_name: "Town Square" },
          { name: "support" },
          { display_name: "Invalid" } as never,
        ],
        is_active: true,
        default_locale: "fa",
        products: [
          { name: "IaaS" },
          { name: "" },
          { id: 3 } as never,
        ],
      },
      channel: { visibility: "private", is_active: false, sync_status: "stale" },
    });
    expect(result).toMatchObject({
      thread: { customer_posts_count: 8 },
      team: {
        members_count: 120,
        channels: [
          { name: "town-square", display_name: "Town Square" },
          { name: "support" },
        ],
        is_active: true,
        default_locale: "fa",
        products: [{ name: "IaaS" }],
      },
      channel: { visibility: "private", is_active: false, sync_status: "stale" },
    });
  });

  it("does not accept raw or unexpected channel visibility values", () => {
    const result = normalizeNotifierContext(row, {
      channel: { visibility: "O" as never },
    });
    expect(result.channel?.visibility).toBeUndefined();
  });

  it("ignores legacy context fields that are outside the allowlist", () => {
    const result = normalizeNotifierContext(row, {
      thread: {
        notification_id: 42,
        message: "Safe",
        mattermost_post_id: "hidden",
      } as never,
      user: {
        username: "sam",
        mattermost_user_id: "hidden",
        position: "hidden",
      } as never,
      team: {
        name: "Core",
        mattermost_team_id: "hidden",
        products: [{ id: 1, name: "IaaS" }],
      } as never,
      channel: {
        name: "support",
        mattermost_channel_id: "hidden",
        purpose: "hidden",
      } as never,
      operational: { assigned_to: "hidden" },
    } as never);
    expect(result.thread).not.toHaveProperty("mattermost_post_id");
    expect(result.user).not.toHaveProperty("mattermost_user_id");
    expect(result.user).not.toHaveProperty("position");
    expect(result.team).not.toHaveProperty("mattermost_team_id");
    expect(result.channel).not.toHaveProperty("mattermost_channel_id");
    expect(result.channel).not.toHaveProperty("purpose");
    expect(result).not.toHaveProperty("operational");
  });

  it("normalizes at most ten recent threads and drops invalid rows", () => {
    const input = [
      null,
      { id: 1, message: "One", is_read: false },
      ...Array.from({ length: 12 }, (_, index) => ({ id: index + 2 })),
    ];
    const result = normalizeRecentThreads(input);
    expect(result).toHaveLength(10);
    expect(result[0]).toMatchObject({
      id: 1,
      message: "One",
      is_read: false,
      comments_count: 0,
      new_messages_count: 0,
    });
    expect(result[1].message).toBe("No message preview");
  });

  it("formats unavailable and zero values consistently", () => {
    expect(displayValue(undefined)).toBe("Not available");
    expect(displayValue(0)).toBe("0");
    expect(displayValue(false)).toBe("No");
  });

  it("classifies restricted, unavailable, server, and network context errors", () => {
    expect(
      classifyContextLoadError(
        new HttpError({ status: 403, message: "forbidden" }),
      ),
    ).toEqual({
      kind: "restricted",
      status: 403,
      message: "You do not have access to detailed context data.",
      retryable: false,
    });
    expect(
      classifyContextLoadError(
        new HttpError({ status: 404, message: "not found" }),
      ),
    ).toMatchObject({ kind: "unavailable", status: 404, retryable: true });
    expect(
      classifyContextLoadError(
        new HttpError({ status: 500, message: "failed" }),
      ),
    ).toMatchObject({ kind: "partial", status: 500, retryable: true });
    expect(classifyContextLoadError(new Error("offline"))).toMatchObject({
      kind: "partial",
      retryable: true,
    });
  });

  it("keeps row fallback usable when detailed context is unavailable", () => {
    const fallback = normalizeNotifierContext(row, null);
    expect(fallback).toMatchObject({
      thread: { notification_id: 42, message: "Root message" },
      user: { display_name: "Sam" },
      team: { name: "Core" },
      channel: { name: "support" },
    });
  });

  it("invalidates stale requests when the selected thread changes", () => {
    const epoch = new ContextRequestEpoch();
    const first = epoch.begin();
    expect(epoch.isCurrent(first)).toBe(true);
    epoch.reset();
    expect(epoch.isCurrent(first)).toBe(false);
    const second = epoch.begin();
    expect(epoch.isCurrent(second)).toBe(true);
  });

  it("caches empty recent results and allows an explicit retry", () => {
    expect(shouldLoadRecent(false, false)).toBe(true);
    expect(shouldLoadRecent(false, true)).toBe(false);
    expect(shouldLoadRecent(true, false)).toBe(false);
    expect(shouldLoadRecent(true, false, true)).toBe(true);
  });

  it("refreshes authoritative context once after a successful mutation", async () => {
    const coordinator = new MutationCoordinator();
    const mutation = vi.fn().mockResolvedValue("ok");
    const refresh = vi.fn().mockResolvedValue(undefined);
    await expect(coordinator.run("assign", mutation, refresh)).resolves.toEqual(
      {
        executed: true,
        value: "ok",
      },
    );
    expect(mutation).toHaveBeenCalledTimes(1);
    expect(refresh).toHaveBeenCalledTimes(1);
  });

  it("prevents duplicate mutations while pending and skips refresh on failure", async () => {
    const coordinator = new MutationCoordinator();
    let release: (() => void) | undefined;
    const mutation = vi.fn(
      () =>
        new Promise<void>((resolve) => {
          release = resolve;
        }),
    );
    const refresh = vi.fn().mockResolvedValue(undefined);
    const first = coordinator.run("read", mutation, refresh);
    await expect(coordinator.run("read", mutation, refresh)).resolves.toEqual({
      executed: false,
    });
    expect(coordinator.isPending("read")).toBe(true);
    release?.();
    await first;
    expect(mutation).toHaveBeenCalledTimes(1);
    expect(refresh).toHaveBeenCalledTimes(1);
    expect(coordinator.isPending("read")).toBe(false);

    const failedRefresh = vi.fn();
    await expect(
      coordinator.run(
        "incident",
        () => Promise.reject(new Error("failed")),
        failedRefresh,
      ),
    ).rejects.toThrow("failed");
    expect(failedRefresh).not.toHaveBeenCalled();
    expect(coordinator.isPending("incident")).toBe(false);
  });

  it("gates confirmed actions and executes them only once after confirmation", async () => {
    const coordinator = new ConfirmationActionCoordinator();
    const mutation = vi.fn().mockResolvedValue(undefined);

    await expect(coordinator.confirm()).resolves.toEqual({ executed: false });
    expect(mutation).not.toHaveBeenCalled();
    expect(coordinator.request(mutation)).toBe(true);
    expect(mutation).not.toHaveBeenCalled();
    await expect(coordinator.confirm()).resolves.toEqual({ executed: true });
    expect(mutation).toHaveBeenCalledTimes(1);
    await expect(coordinator.confirm()).resolves.toEqual({ executed: false });
    expect(mutation).toHaveBeenCalledTimes(1);
  });

  it("keeps a failed confirmed action available for retry and prevents duplicate confirmation", async () => {
    const coordinator = new ConfirmationActionCoordinator();
    let reject: ((error: Error) => void) | undefined;
    const mutation = vi.fn(
      () =>
        new Promise<void>((_, rejectPromise) => {
          reject = rejectPromise;
        }),
    );
    coordinator.request(mutation);
    const first = coordinator.confirm();
    await expect(coordinator.confirm()).resolves.toEqual({ executed: false });
    reject?.(new Error("failed"));
    await expect(first).rejects.toThrow("failed");
    expect(coordinator.isPending()).toBe(false);
    mutation.mockResolvedValueOnce(undefined);
    await expect(coordinator.confirm()).resolves.toEqual({ executed: true });
    expect(mutation).toHaveBeenCalledTimes(2);
  });

  it("uses the Clipboard API when available", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    await expect(copyContextValue("user-1", { writeText })).resolves.toBe(true);
    expect(writeText).toHaveBeenCalledWith("user-1");
  });
});
