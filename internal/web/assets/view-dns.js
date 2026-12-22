// The DNS page: headscale's DNS settings read from its config (read-only) and
// the extra records stored in dns.extra_records_path, editable when the panel
// can write that file. Headscale watches the file, so no restart is needed.
import { el, button, menu } from "./dom.js";
import { t } from "./i18n.js";
import { api } from "./api.js";
import { createTable, badge } from "./tables.js";
import { pageHead, note, chips } from "./ui.js";
import { recordDialog, deleteRecord } from "./dns-dialogs.js";

function onOff(value) {
	return badge(value ? t("on") : t("off"), value ? "ok" : "");
}

function detailRow(label, value) {
	const content = value instanceof Node ? value : el("span", { text: value == null || value === "" ? "—" : String(value) });
	return el("tr", {}, el("td", { class: "dim", text: label }), el("td", {}, content));
}

function sectionHead(title, subtitle, action) {
	return el("div", { class: "section-head" },
		el("div", { class: "text" },
			el("h3", { text: title }),
			subtitle ? el("p", { class: "muted", text: subtitle }) : null,
		),
		action ? el("div", { class: "actions" }, action) : null,
	);
}

function recordsTable(app, status, canManage) {
	const records = status.records || [];
	const editable = !!status.editable && canManage;
	return createTable({
		columns: [
			{ key: "name", label: "Domain", sortValue: (record) => record.name.toLowerCase(), render: (record) => el("span", { class: "mono", text: record.name }) },
			{ key: "type", label: "Type", render: (record) => badge(record.type, "accent") },
			{ key: "value", label: "Value", render: (record) => el("span", { class: "mono", text: record.value }) },
		],
		rows: records,
		searchable: records.length > 5,
		searchPlaceholder: "Filter records",
		empty: t("No extra records."),
		rowMenu: editable
			? (record, anchor) => {
				const index = records.indexOf(record);
				menu(anchor, [
					{ label: t("Edit"), iconName: "edit", do: () => recordDialog(app, status, index) },
					{ label: t("Delete"), iconName: "delete", danger: true, do: () => deleteRecord(app, status, index) },
				]);
			}
			: null,
	}).el;
}

function inlineRecordsTable(records) {
	return createTable({
		columns: [
			{ key: "name", label: "Domain", render: (record) => el("span", { class: "mono", text: record.name }) },
			{ key: "type", label: "Type", render: (record) => badge(record.type, "accent") },
			{ key: "value", label: "Value", render: (record) => el("span", { class: "mono", text: record.value }) },
		],
		rows: records,
		searchable: false,
		sortable: false,
		empty: t("No extra records."),
	}).el;
}

export async function renderDNS(app) {
	const status = await api("/dns");
	const canManage = app.can("dns.manage");
	const head = pageHead(t("DNS"), t("Headscale's DNS settings and extra records."));

	if (!status.available) {
		return el("div", { class: "stack" },
			head,
			note(t("The headscale configuration could not be read. If the panel cannot read config.yaml, the DNS page stays unavailable.")),
			el("div", { class: "card" }, el("div", { class: "card-body" },
				el("p", { class: "muted mono", text: status.error || t("No DNS settings returned.") }),
			)),
		);
	}

	const settings = status.settings || {};
	const splitRows = Object.entries(settings.split_dns || {}).map(([domain, servers]) => ({ domain, servers }));
	const settingsTable = el("table", { class: "data detail" }, el("tbody", {},
		detailRow(t("MagicDNS"), onOff(settings.magic_dns)),
		detailRow(t("Base domain"), el("span", { class: "mono", text: settings.base_domain || "—" })),
		detailRow(t("Override local DNS"), onOff(settings.override_local_dns)),
		detailRow(t("Global nameservers"), chips(settings.nameservers || [])),
		detailRow(t("Search domains"), chips(settings.search_domains || [])),
		detailRow(t("Split DNS"), splitRows.length
			? el("div", { class: "stack" }, ...splitRows.map((row) => el("div", {},
				el("span", { class: "mono", text: `${row.domain}: ` }),
				chips(row.servers),
			)))
			: el("span", { class: "dim", text: "—" })),
	));
	const settingsCard = el("div", { class: "card" },
		el("div", { class: "card-head" }, el("h3", { text: t("Headscale DNS settings") })),
		el("div", { class: "card-body stack" },
			el("p", { class: "hint", text: t("Read-only: the panel does not write headscale's config.yaml.") }),
			settingsTable,
		),
	);

	const blocks = [head];
	if (!canManage) blocks.push(note(t("Read-only: your role can view DNS settings but not change records.")));
	blocks.push(settingsCard);
	const notices = [];
	if (!status.extra_records_path) {
		notices.push(note(t("headscale's dns.extra_records_path is not set. Add it to config.yaml (a JSON file path) to edit records here; inline extra_records are shown read-only.")));
	} else if (status.records_error) {
		notices.push(note(t("Records file: {{.Error}}", { Error: status.records_error })));
	}
	const addButton = status.editable && canManage
		? button(t("Add record"), { role: "tonal sm", iconName: "add", onClick: () => recordDialog(app, status, -1) })
		: null;

	blocks.push(el("div", { class: "stack" },
		sectionHead(t("Extra records"), t("A and AAAA records from dns.extra_records_path."), addButton),
		...notices,
		status.extra_records_path
			? el("p", { class: "hint", text: t("Path: {{.Path}}", { Path: status.extra_records_path }) })
			: null,
		recordsTable(app, status, canManage),
	));

	const inline = status.inline_records || [];
	if (status.extra_records_path && inline.length > 0) {
		blocks.push(el("div", { class: "stack" },
			el("p", { class: "hint", text: t("Inline records from config.yaml are shown here read-only; use the records file above to manage records from this page.") }),
			inlineRecordsTable(inline),
		));
	}

	return el("div", { class: "stack" }, ...blocks);
}
