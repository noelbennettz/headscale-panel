// Shared pieces of the Access control tabs: list normalisation, section heads
// and the small tables each section uses.
import { el, button, menu } from "./dom.js";
import { t } from "./i18n.js";
import { createTable } from "./tables.js";

export function asList(value) {
	return Array.isArray(value) ? value : [];
}

export function sectionHead(title, subtitle, action) {
	return el("div", { class: "section-head" },
		el("div", { class: "text" },
			el("h3", { text: title }),
			subtitle ? el("p", { class: "muted", text: subtitle }) : null,
		),
		action ? el("div", { class: "actions" }, action) : null,
	);
}

export function addButton(label, onClick) {
	return button(label, { role: "tonal sm", iconName: "add", onClick });
}

export function tableFor(columns, rows, empty, rowMenu) {
	return createTable({ columns, rows, searchable: false, sortable: false, empty, rowMenu }).el;
}

export function editDeleteMenu(anchor, onEdit, onDelete) {
	menu(anchor, [
		{ label: t("Edit"), iconName: "edit", do: onEdit },
		{ label: t("Delete"), iconName: "delete", danger: true, do: onDelete },
	]);
}

export function normalizeAuto(auto) {
	if (auto.routes && Object.keys(auto.routes).length === 0) delete auto.routes;
	if (Array.isArray(auto.exitNode) && auto.exitNode.length === 0) delete auto.exitNode;
	return auto;
}
