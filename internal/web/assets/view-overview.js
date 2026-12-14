// The landing page: four figures about the tailnet and the machines that need
// attention (expired or expiring within a week).
import { el, button } from "./dom.js";
import { t } from "./i18n.js";
import { createTable, badge } from "./tables.js";
import { pageHead, statCard, emptyState } from "./ui.js";
import { epoch, isExpired, expiresSoon, relative } from "./format.js";
import * as router from "./router.js";

export function renderOverview(app) {
	const nodes = app.state.nodes;
	const users = app.state.users;
	const keys = app.state.keys;
	const meta = app.state.meta;

	const online = nodes.filter((node) => node.online).length;
	const activeKeys = keys.filter((key) => !key.used && (key.expiration === 0 || key.expiration * 1000 > Date.now())).length;
	const attention = nodes.filter((node) => isExpired(node.expiry) || expiresSoon(node.expiry));

	const stats = el("div", { class: "stats" },
		statCard("server", t("Machines"), nodes.length, t("{{.Online}} of {{.Total}} online", { Online: online, Total: nodes.length })),
		statCard("users", t("Users"), users.length, t("Headscale users")),
		statCard("key", t("Auth keys"), activeKeys, t("{{.Total}} total", { Total: keys.length })),
		statCard("globe", t("Headscale"), meta.headscale_version || "—", meta.headscale_error ? t("Unreachable") : t("Panel {{.Version}}", { Version: meta.panel_version || "dev" })),
	);

	let attentionNode;
	if (attention.length === 0) {
		attentionNode = emptyState(t("Nothing needs attention"),
			t("No machine is expired or expires within seven days."));
	} else {
		const table = createTable({
			columns: [
				{
					key: "name", label: "Machine", sortValue: (node) => node.name.toLowerCase(),
					render: (node) => {
						const link = el("a", { href: router.href("machines"), text: node.name });
						return link;
					},
				},
				{ key: "user", label: "User", sortValue: (node) => node.user || "", render: (node) => node.user || "—" },
				{
					key: "expiry", label: "Expiry",
					render: (node) => {
						const tone = isExpired(node.expiry) ? "bad" : "warn";
						const label = isExpired(node.expiry) ? t("Expired") : t("Expires {{.When}}", { When: relative(node.expiry) });
						return badge(label, tone);
					},
				},
				{ key: "when", label: "Expires at", sortValue: (node) => node.expiry, render: (node) => epoch(node.expiry) },
			],
			rows: attention,
			searchable: false,
			sortable: true,
			empty: t("Nothing needs attention"),
		});
		attentionNode = table.el;
	}

	const content = el("div", { class: "stack" },
		pageHead(t("Overview"), t("Everything this headscale server runs, and what it is doing right now.")),
		stats,
		attentionNode,
	);

	return content;
}
