import { afterEach, describe, expect, it, vi } from "vitest";
import { getGraph, mergeGraphPage, type GraphSnapshotDto } from "./graph";

afterEach(() => vi.unstubAllGlobals());

const node = (id: string): GraphSnapshotDto["nodes"][number] => ({
  kind: "hint",
  node_id: id,
  challenge_id: "ch_1",
  environment: "production",
  title: id,
  content: id,
  state: "active",
  source: "operator",
  confidence: 1,
  created_at: 1,
  updated_at: 1,
});

const page = (ids: string[], cursor: string | null, hasMore: boolean): GraphSnapshotDto => ({
  challenge_id: "ch_1",
  environment: "production",
  revision: "rev-1",
  nodes: ids.map(node),
  edges: [],
  assets: [],
  anchors: [],
  next_cursor: cursor,
  has_more: hasMore,
});

describe("graph pagination", () => {
  it("passes limit and an opaque cursor without constructing one", async () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response(JSON.stringify(page(["h1"], null, false))));
    vi.stubGlobal("fetch", fetchMock);
    await getGraph("ch_1", "production", undefined, { limit: 50, cursor: "opaque/next+token" });
    const url = String(fetchMock.mock.calls[0][0]);
    expect(url).toContain("challenge_id=ch_1");
    expect(url).toContain("limit=50");
    expect(url).toContain("cursor=opaque%2Fnext%2Btoken");
  });

  it("merges pages without duplicating nodes at page edges", () => {
    const merged = mergeGraphPage(page(["h1", "h2"], "c2", true), page(["h2", "h3"], null, false));
    expect(merged.nodes.map(item => item.node_id)).toEqual(["h1", "h2", "h3"]);
    expect(merged.revision).toBe("rev-1");
    expect(merged.has_more).toBe(false);
    expect(merged.next_cursor).toBeNull();
  });

  it("starts over when the challenge changes", () => {
    const other = { ...page(["x"], null, false), challenge_id: "ch_2" };
    expect(mergeGraphPage(page(["h1"], "c2", true), other).nodes.map(item => item.node_id)).toEqual(["x"]);
  });
});
