// The Machines page: every node headscale knows, with a filter box, sortable
// columns, a detail dialog on row click and the full action menu per row.
import { el, button } from "./dom.js";
import { t } from "./i18n.js";
import { createTable, badge } from "./tables.js";
import { pageHead, chips } from "./ui.js";
import { epoch, isExpired, expiresSoon, relative } from "./format.js";
import { nodeMenu } from "./node-actions.js";
import { nodeDetailsDialog, nodeRegisterDialog } from "./node-dialogs.js";

function expiryCell(node) {
	if (!node.expiry) {
		return el("span", { class: "dim", text: t("Never") });
	}
	if (isExpired(node.expiry)) {
		return badge(t("Expired"), "bad");
	}
	if (expiresSoon(node.expiry)) {
		return badge(t("Expires {{.When}}", { When: relative(node.expiry) }), "warn");
	}
	return epoch(node.expiry);
}

export function renderMachines(app) {
	const canManage = app.can("nodes.manage");
	const table = createTable({
		columns: [
			{
				key: "name", label: "Machine", sortValue: (node) => node.name.toLowerCase(),
				render: (node) => el("span", {},
					el("strong", { text: node.name }),
					node.hostname && node.hostname !== node.name
						? el("span", { class: "dim", text: ` · ${node.hostname}` })
						: null,
				),
			},
			{ key: "user", label: "User", sortValue: (node) => node.user || "", render: (node) => node.user || "—" },
			{ key: "addresses", label: "Address", render: (node) => el("span", { class: "mono", text: node.addresses.join(", ") || "—" }) },
			{
				key: "online", label: "Status",
				render: (node) => badge(node.online ? t("online") : t("offline"), node.online ? "ok" : ""),
			},
			{ key: "last_seen", label: "Last seen", sortValue: (node) => node.last_seen, render: (node) => epoch(node.last_seen) },
			{ key: "expiry", label: "Expiry", sortValue: (node) => node.expiry, render: expiryCell },
			{ key: "tags", label: "Tags", render: (node) => chips(node.tags) },
		],
		rows: app.state.nodes,
		searchable: true,
		searchPlaceholder: "Filter machines",
		empty: "No machines yet.",
		filter: (node) => [node.name, node.hostname, node.user, ...node.addresses, ...node.tags].join(" ").toLowerCase(),
		rowMenu: canManage ? (node, anchor) => nodeMenu(app, node, anchor) : null,
		onRowClick: (node) => nodeDetailsDialog(app, node),
		initialSort: "name",
	});

	return el("div", { class: "stack" },
		pageHead(t("Machines"), t("Every machine registered with headscale."), canManage ? [
			button(t("Add machine"), { role: "filled", iconName: "add", onClick: () => nodeRegisterDialog(app) }),
		] : []),
		table.el,
	);
}
