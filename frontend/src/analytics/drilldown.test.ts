import { describe, expect, it } from "vitest";
import {
  analyticsAttentionTarget,
  analyticsBreakdownTarget,
  analyticsRiskTarget,
  readAdvancedSearchDrilldown,
  readNotifierDrilldown,
} from "./drilldown";

describe("analytics drill-down contract", () => {
  it("maps exact risk KPIs to filters consumed by destination views", () => {
    expect(analyticsRiskTarget("waiting")).toEqual({
      path: "/notifier",
      query: { section: "waiting" },
      exact: true,
    });
    expect(analyticsRiskTarget("incident")).toEqual({
      path: "/notifier",
      query: { section: "incident" },
      exact: true,
    });
    expect(
      readNotifierDrilldown(analyticsRiskTarget("waiting").query),
    ).toMatchObject({
      section: "waiting",
    });
    expect(analyticsRiskTarget("open")).toEqual({
      path: "/notifier",
      query: { section: "normal" },
      exact: true,
    });
    expect(
      readNotifierDrilldown(analyticsRiskTarget("open").query),
    ).toMatchObject({
      section: "normal",
    });
  });

  it("maps SLA and unread to exact advanced-search filters", () => {
    const unread = analyticsRiskTarget("unread");
    const sla = analyticsRiskTarget("sla");
    expect(unread.exact).toBe(true);
    expect(sla.exact).toBe(true);
    expect(readAdvancedSearchDrilldown(unread.query).unreadOnly).toBe(
      "true",
    );
    expect(readAdvancedSearchDrilldown(sla.query).firstReplySLA).toBe(
      "first_reply_breached",
    );
  });

  it("opens an attention item by exact notification id", () => {
    const target = analyticsAttentionTarget(42);
    expect(readNotifierDrilldown(target.query).threadID).toBe(42);
  });

  it("maps all breakdown dimensions to consumed notifier filters", () => {
    expect(
      readNotifierDrilldown(analyticsBreakdownTarget("agent", "7").query)
        .assignedTo,
    ).toBe("7");
    expect(
      readNotifierDrilldown(analyticsBreakdownTarget("team", "team-1").query)
        .teamID,
    ).toBe("team-1");
    expect(
      readNotifierDrilldown(
        analyticsBreakdownTarget("channel", "channel-1").query,
      ).channelID,
    ).toBe("channel-1");
  });

  it("rejects malformed thread, section, and boolean query values", () => {
    expect(
      readNotifierDrilldown({ thread_id: "no", section: "archived" }),
    ).toEqual({
      threadID: undefined,
      section: undefined,
      assignedTo: undefined,
      teamID: undefined,
      channelID: undefined,
    });
    expect(
      readAdvancedSearchDrilldown({
        unread: "yes",
        first_reply_sla: "invalid",
      }),
    ).toMatchObject({
      unreadOnly: undefined,
      firstReplySLA: undefined,
    });
  });
});
