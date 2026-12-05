import { describe, expect, it } from "vitest";
import {
  campaignActions,
  unknownVariables,
  validateTemplate,
} from "./validators";
describe("survey validation", () => {
  it("rejects unknown variables and missing labels", () => {
    expect(unknownVariables("Hi {{bad}}")).toEqual(["bad"]);
    expect(
      validateTemplate({ name: "", message: "", option_labels: [] }),
    ).toHaveProperty("name");
  });
  it("maps campaign actions by status", () => {
    expect(campaignActions("paused").canResume).toBe(true);
    expect(campaignActions("sending").canPause).toBe(true);
    expect(campaignActions("completed_with_errors").canRetry).toBe(true);
  });
});
