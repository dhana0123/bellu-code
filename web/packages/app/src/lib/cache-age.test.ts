import { describe, expect, test } from "vitest"
import { formatAge } from "./cache-age"

describe("formatAge", () => {
  test.each([
    [0, "Updated just now"],
    [59, "Updated just now"],
    [60, "Updated 1m ago"],
    [3599, "Updated 59m ago"],
    [3600, "Updated 1h ago"],
    [86399, "Updated 23h ago"],
    [86400, "Updated 1d ago"],
    [200000, "Updated 2d ago"],
    [-5, "Updated just now"],
    [NaN, "Updated just now"],
    [Infinity, "Updated just now"],
  ])("%s -> %s", (input, out) => expect(formatAge(input)).toBe(out))
})
