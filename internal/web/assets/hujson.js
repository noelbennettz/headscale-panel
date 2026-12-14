// HuJSON handling for the Access control page: a tolerant parser (line and
// block comments, trailing commas), a writer, a line diff for the preview and
// a formatter. Structured edits regenerate the text, which drops comments and
// trailing commas - the page says so before you edit.

export function parseHuJSON(text) {
	const source = stripComments(String(text || ""));
	const cleaned = stripTrailingCommas(source);
	const parsed = JSON.parse(cleaned);
	if (parsed === null || typeof parsed !== "object" || Array.isArray(parsed)) {
		throw new Error("the policy must be a JSON object");
	}
	return parsed;
}

function stripComments(text) {
	let out = "";
	let inString = false;
	let escaped = false;
	for (let i = 0; i < text.length; i++) {
		const ch = text[i];
		const next = text[i + 1];
		if (inString) {
			out += ch;
			if (escaped) escaped = false;
			else if (ch === "\\") escaped = true;
			else if (ch === '"') inString = false;
			continue;
		}
		if (ch === '"') {
			inString = true;
			out += ch;
			continue;
		}
		if (ch === "/" && next === "/") {
			i += 2;
			while (i < text.length && text[i] !== "\n") i++;
			if (i < text.length) out += text[i];
			continue;
		}
		if (ch === "/" && next === "*") {
			i += 2;
			while (i < text.length && !(text[i] === "*" && text[i + 1] === "/")) i++;
			i++;
			continue;
		}
		out += ch;
	}
	return out;
}

function stripTrailingCommas(text) {
	let out = "";
	let inString = false;
	let escaped = false;
	for (let i = 0; i < text.length; i++) {
		const ch = text[i];
		if (inString) {
			out += ch;
			if (escaped) escaped = false;
			else if (ch === "\\") escaped = true;
			else if (ch === '"') inString = false;
			continue;
		}
		if (ch === '"') {
			inString = true;
			out += ch;
			continue;
		}
		if (ch === ",") {
			let look = i + 1;
			while (look < text.length && /\s/.test(text[look])) look++;
			if (text[look] === "}" || text[look] === "]") continue;
		}
		out += ch;
	}
	return out;
}

// stringifyPolicy renders the policy object with two-space indentation.
export function stringifyPolicy(policy) {
	return `${JSON.stringify(policy, null, 2)}\n`;
}

// formatPolicyText reindents a policy; comments and trailing commas are lost.
export function formatPolicyText(text) {
	return stringifyPolicy(parseHuJSON(text));
}

// lineDiff returns [{type: "same"|"add"|"del", text}] from an LCS of the two
// texts. Very large policies fall back to remove-all/add-all rather than
// allocating a huge table.
export function lineDiff(beforeText, afterText) {
	const before = String(beforeText || "").replace(/\n$/, "").split("\n");
	const after = String(afterText || "").replace(/\n$/, "").split("\n");
	if (before.length * after.length > 4_000_000) {
		return [
			...before.map((text) => ({ type: "del", text })),
			...after.map((text) => ({ type: "add", text })),
		];
	}
	const table = Array.from({ length: before.length + 1 }, () => new Uint32Array(after.length + 1));
	for (let i = before.length - 1; i >= 0; i--) {
		for (let j = after.length - 1; j >= 0; j--) {
			table[i][j] = before[i] === after[j]
				? table[i + 1][j + 1] + 1
				: Math.max(table[i + 1][j], table[i][j + 1]);
		}
	}
	const out = [];
	let i = 0;
	let j = 0;
	while (i < before.length && j < after.length) {
		if (before[i] === after[j]) {
			out.push({ type: "same", text: before[i] });
			i++;
			j++;
		} else if (table[i + 1][j] >= table[i][j + 1]) {
			out.push({ type: "del", text: before[i] });
			i++;
		} else {
			out.push({ type: "add", text: after[j] });
			j++;
		}
	}
	while (i < before.length) out.push({ type: "del", text: before[i++] });
	while (j < after.length) out.push({ type: "add", text: after[j++] });
	return out;
}
