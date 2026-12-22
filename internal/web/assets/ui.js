// Small view helpers shared by every page: the page head, stat cards, form
// fields, chips and a copy button.
import { el, button, snack, icon } from "./dom.js";
import { t } from "./i18n.js";

export function pageHead(title, subtitle, actions = []) {
	const head = el("div", { class: "page-head" },
		el("div", { class: "text" },
			el("h2", { text: title }),
			subtitle ? el("p", { text: subtitle }) : null,
		),
		actions.length ? el("div", { class: "actions" }, ...actions) : null,
	);
	return head;
}

export function statCard(iconName, label, value, foot = "") {
	return el("div", { class: "stat" },
		el("div", { class: "label" }, icon(iconName), el("span", { text: label })),
		el("div", { class: "value", text: String(value) }),
		foot ? el("div", { class: "foot", text: foot }) : null,
	);
}

export function field(labelText, input, hint = "") {
	const id = input.id || `f-${Math.random().toString(36).slice(2, 8)}`;
	input.id = id;
	return el("div", { class: "field" },
		el("label", { for: id, text: labelText }),
		input,
		hint ? el("span", { class: "hint", text: hint }) : null,
	);
}

export function textInput({ value = "", placeholder = "", type = "text" } = {}) {
	return el("input", { type, value, placeholder, autocomplete: "off", spellcheck: "false" });
}

export function textArea({ value = "", rows = 18, placeholder = "" } = {}) {
	const area = el("textarea", { rows: String(rows), placeholder, spellcheck: "false" });
	area.value = value;
	area.className = "mono policy-editor";
	return area;
}

export function select(options, value = "") {
	const node = el("select");
	for (const option of options) {
		const entry = el("option", { value: option.value, text: option.label });
		if (String(option.value) === String(value)) entry.selected = true;
		node.append(entry);
	}
	return node;
}

export function checkbox(labelText, checked = false) {
	const input = el("input", { type: "checkbox", checked });
	return {
		input,
		node: el("label", { class: "switch" }, input, el("span", { text: labelText })),
	};
}

export function chips(values, tone = "") {
	if (!values || values.length === 0) return el("span", { class: "dim", text: "—" });
	return el("span", { class: "chips" }, ...values.map((value) => el("span", { class: `badge ${tone}`.trim(), text: value })));
}

export function copyButton(value, label = "") {
	const node = button(label || t("Copy"), {
		role: "tonal sm",
		iconName: "copy",
		onClick: async () => {
			try {
				await navigator.clipboard.writeText(value);
				snack(t("Copied."));
			} catch {
				snack(t("Could not copy to the clipboard."), { bad: true });
			}
		},
	});
	return node;
}

export function note(text) {
	return el("div", { class: "notice", text });
}

export function emptyState(title, text) {
	return el("div", { class: "empty" },
		el("h3", { text: title }),
		el("p", { text }),
	);
}

const ROLE_LABELS = {
	admin: "Administrator",
	operator: "Zone operator",
	viewer: "Viewer",
};

const ROLE_DESCRIPTIONS = {
	admin: "Full access, including panel users, settings, access control and DNS.",
	operator: "Manages machines and auth keys only for the selected zones (headscale users).",
	viewer: "Read-only access to every page; cannot change anything.",
};

export function roleLabel(role) {
	return t(ROLE_LABELS[role] || role);
}

export function roleDescription(role) {
	return t(ROLE_DESCRIPTIONS[role] || "");
}

// zoneNames maps headscale user IDs to their current names; an ID whose user
// disappeared from headscale still shows as #ID instead of vanishing.
export function zoneNames(app, ids) {
	const byId = new Map((app.state.users || []).map((user) => [Number(user.id), user.name]));
	return (ids || []).map((id) => byId.get(Number(id)) || `#${id}`);
}
