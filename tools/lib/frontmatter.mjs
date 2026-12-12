// A small reader of the front matter the records use: `key: value` lines, inline lists (`[a, b]`), block lists (`- item` lines under
// `key:`), and one level of nested `key:` with indented `name: value` lines (an ADR's `parts`). It is not YAML: a record that needs
// more than that is written in simpler fields. A line it does not read is returned in `skipped`, never dropped in silence: a dropped
// line would turn a check off without a word.

/** Removes one pair of matching quotes from a value. */
function unquote(text) {
  const value = text.trim();
  if (value.length >= 2 && (value[0] === '"' || value[0] === "'") && value.at(-1) === value[0]) {
    return value[0] === '"' ? safeJson(value) : value.slice(1, -1);
  }
  return value;
}

function safeJson(text) {
  try {
    return JSON.parse(text);
  } catch {
    return text.slice(1, -1);
  }
}

/** A scalar or an inline list. */
function readValue(text) {
  const value = text.trim();
  if (value.startsWith("[") && value.endsWith("]")) {
    const inner = value.slice(1, -1).trim();
    return inner === "" ? [] : inner.split(",").map((item) => unquote(item));
  }
  return unquote(value);
}

const isEmptyMap = (value) => typeof value === "object" && !Array.isArray(value) && Object.keys(value).length === 0;

/**
 * Splits a Markdown file into its front matter and its body.
 * @returns {{ data: Record<string, string | string[] | Record<string, string>>, body: string, line: number,
 *   skipped: { line: number, text: string }[] } | null}
 *   null when the file does not start with a `---` block; `line` is the body's first line number; `skipped` holds each line of the
 *   block that was not read, with its line number in the file.
 */
export function parseFrontMatter(text) {
  const match = /^---\r?\n([\s\S]*?)\r?\n---[ \t]*(?:\r?\n|$)/.exec(text);
  if (!match) return null;
  const data = {};
  const skipped = [];
  let current = null; // the key whose value is on the lines below it
  let indent = null; // how far the names of the current map are indented
  match[1].split(/\r?\n/).forEach((raw, index) => {
    if (raw.trim() === "" || raw.trim().startsWith("#")) return;
    const skip = () => skipped.push({ line: index + 2, text: raw.trim() });

    const item = /^[ \t]*-(?:[ \t]+(.*))?$/.exec(raw);
    if (item) {
      if (current && isEmptyMap(data[current])) data[current] = [];
      if (current && Array.isArray(data[current]) && item[1]?.trim()) data[current].push(unquote(item[1]));
      else skip();
      return;
    }

    const nested = /^([ \t]+)([^:]+?):[ \t]*(.*)$/.exec(raw);
    if (nested && current && !Array.isArray(data[current])) {
      indent ??= nested[1].length;
      if (nested[1].length !== indent) return skip();
      data[current][nested[2].trim()] = unquote(nested[3]);
      return;
    }

    const top = /^([A-Za-z][\w-]*):[ \t]*(.*)$/.exec(raw);
    if (!top) return skip();
    const [, key, value] = top;
    if (Object.hasOwn(data, key)) skip(); // written twice: the later one is read, and the writer is told
    indent = null;
    if (value.trim() === "") {
      data[key] = {};
      current = key;
    } else {
      if (value.trim().startsWith("[") && !value.trim().endsWith("]")) skip(); // a list that is not closed
      data[key] = readValue(value);
      current = null;
    }
  });
  return { data, body: text.slice(match[0].length), line: match[0].split("\n").length, skipped };
}

/** A field as a list of strings: a list as it is, a scalar as one item, an empty or missing field as none. */
export function asList(value) {
  if (Array.isArray(value)) return value;
  if (typeof value === "string" && value !== "") return [value];
  return [];
}
