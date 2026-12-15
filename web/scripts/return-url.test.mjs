import assert from "node:assert/strict";
import { test } from "node:test";
import { returnUrl } from "../src/lib/return-url.ts";

test("sign-in returns to a local destination with its parameters", () => {
  const origin = "https://cv.example";
  assert.equal(returnUrl("/en/reports?q=2#latest", origin, "/reports"), `${origin}/en/reports?q=2#latest`);
  for (const next of [null, "//other.example", "/\\other.example", "/\t/other.example", "https://other.example", "//["]) {
    assert.equal(returnUrl(next, origin, "/reports"), `${origin}/reports`);
  }
});
