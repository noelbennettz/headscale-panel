// The dictionary the server wrote into the page and the lookup that fills its
// placeholders. Keys are the English source text; every language file carries
// the same flat map of strings.

const block = document.getElementById("dict");
const dict = block ? JSON.parse(block.textContent) : {};

// t is one sentence: the key looked up, then the {{.Field}} placeholders filled
// from data. A key the dictionary does not carry comes back as it stands, and a
// placeholder with no value leaves the key alone rather than putting "undefined"
// in front of an operator.
export function t(key, data) {
	const sentence = dict[key];
	if (typeof sentence !== "string") {
		return key;
	}
	if (!data || !sentence.includes("{{")) {
		return sentence;
	}

	let missing = false;
	const filled = sentence.replace(/\{\{\.(\w+)\}\}/g, (_, field) => {
		if (data[field] == null) {
			missing = true;
			return "";
		}
		return String(data[field]);
	});
	return missing ? key : filled;
}
