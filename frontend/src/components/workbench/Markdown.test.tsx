import { describe, expect, it } from "vitest";
import { renderToStaticMarkup } from "react-dom/server";
import { Markdown } from "./Markdown";

describe("conversation Markdown", () => {
  it("renders strong text, inline code and safe links without raw HTML", () => {
    const html = renderToStaticMarkup(<Markdown text={"**bold** and `code`\n\n- item\n\n[link](https://example.invalid/x) <script>x</script>"} />);
    expect(html).toContain("<strong>bold</strong>");
    expect(html).toContain("<code>code</code>");
    expect(html).toContain("<li>item</li>");
    expect(html).toContain('href="https://example.invalid/x"');
    expect(html).toContain("&lt;script&gt;x&lt;/script&gt;");
    expect(html).not.toContain("<script>");
  });

  it("drops unsafe link destinations", () => {
    const html = renderToStaticMarkup(<Markdown text={"[bad](javascript:alert(1))"} />);
    expect(html).not.toContain("javascript:");
    expect(html).toContain("bad");
  });
});
