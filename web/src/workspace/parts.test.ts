import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";

import { errorCodeText } from "../api/errorMessages";
import { maxPageBytes, refusal } from "./parts";

// The store's own test reads the same sample (internal/workspace/limit_test.go).
const sample = JSON.parse(readFileSync("../internal/workspace/testdata/page-limit.json", "utf8")) as {
  maxPageBytes: number;
  said: string;
};

describe("the checks made before a file is sent as a page", () => {
  it("refuses a file over the store's limit and names the limit", async () => {
    expect(maxPageBytes).toBe(sample.maxPageBytes);
    expect(errorCodeText("request_too_large", "workspace")).toContain(sample.said);
    const big = new File(["<p>x</p>"], "大.html", { type: "text/html" });
    Object.defineProperty(big, "size", { value: maxPageBytes + 1 });
    expect(await refusal(big)).toBe(errorCodeText("request_too_large", "workspace"));
    const fits = new File(["<p>x</p>"], "小.html", { type: "text/html" });
    expect(await refusal(fits)).toBeUndefined();
  });
});
