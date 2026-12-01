import { describe, it, expect } from "vitest";
import { ERROR_CODES } from "@/lib/constants";

/** 防复辟护栏：启动故障码必须是语义化标识，不能回到 ERR xxxxx 数字暗号。 */
describe("semantic error codes", () => {
  it("uses semantic identifiers instead of legacy numeric ERR codes", () => {
    for (const [name, code] of Object.entries(ERROR_CODES)) {
      expect(code, name).toMatch(/^[A-Z][A-Z0-9_]*$/);
      expect(code, name).not.toMatch(/^ERR \d+$/);
    }
  });
});
