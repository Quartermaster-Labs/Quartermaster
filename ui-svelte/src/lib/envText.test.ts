import { describe, expect, it } from "vitest";
import { envTextIssues } from "./envText";

describe("envTextIssues", () => {
  it("accepts NAME=VALUE, blanks, comments and the none sentinel", () => {
    expect(envTextIssues("# fork\r\nGGML_CUDA_ZC=3\n\n  A = b=c \nEMPTY=")).toEqual([]);
    expect(envTextIssues(" None ")).toEqual([]);
    expect(envTextIssues(undefined)).toEqual([]);
  });

  it("flags a line with no '=' or a bad name, by line number", () => {
    expect(envTextIssues("A=1\nnot env\n1X=2")).toEqual([
      'line 2: "not env" is not NAME=VALUE',
      'line 3: "1X=2" is not NAME=VALUE',
    ]);
  });
});
