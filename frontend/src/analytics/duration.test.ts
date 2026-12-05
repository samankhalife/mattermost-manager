import { describe, expect, it } from "vitest";
import { formatDurationSeconds } from "./duration";

describe("formatDurationSeconds", () => {
  it.each([
    [undefined, "Unavailable"],
    [null, "Unavailable"],
    [0, "0s"],
    [3, "3s"],
    [60, "1m 0s"],
    [125, "2m 5s"],
    [3665, "1h 1m 5s"],
    [86400, "1d 0s"],
    [97325, "1d 3h 2m 5s"],
    [977817, "11d 7h 36m 57s"],
    [-5, "0s"],
    [3.6, "4s"],
  ])("formats %s seconds as %s", (value, expected) => {
    expect(formatDurationSeconds(value)).toBe(expected);
  });
});
