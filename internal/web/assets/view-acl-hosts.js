// The Hosts and Auto approvers sections of the Rules tab.
import { el, button } from "./dom.js";
import { t } from "./i18n.js";
import { chips } from "./ui.js";
import { hostDialog, autoRouteDialog, autoExitDialog } from "./acl-dialogs2.js";
import { asList, addButton, sectionHead, tableFor, editDeleteMenu, normalizeAuto } from "./acl-ui.js";

export function renderHostsSection(policy, update, readOnly = false) {
	const hosts = Object.entries(policy.hosts || {}).map(([name, target]) => ({ name, target: String(target) }));
	const table = tableFor([
		{ key: "name", label: "Host alias", render: (host) => el("span", { class: "mono", text: host.name }) },
		{ key: "target", label: "Address or CIDR", render: (host) => el("span", { class: "mono", text: host.target }) },
	], hosts, t("No host aliases."), readOnly ? null : (host, anchor) => {
		editDeleteMenu(anchor,
			() => hostDialog(host.name, host.target, ({ name, target }) => update((p) => {
				const next = { ...(p.hosts || {}) };
				delete next[host.name];
				next[name] = target;
				p.hosts = next;
			})),
			() => update((p) => {
				const next = { ...(p.hosts || {}) };
				delete next[host.name];
				p.hosts = next;
			}),
		);
	});
	return [
		sectionHead(t("Hosts"), t("Names for IP addresses and CIDR ranges used in rules."),
			readOnly ? null : addButton(t("Add host"), () => hostDialog("", "", ({ name, target }) => update((p) => {
				p.hosts = { ...(p.hosts || {}), [name]: target };
			})))),
		table,
	];
}

export function renderAutoApproversSection(policy, update, readOnly = false) {
	const auto = policy.autoApprovers || {};
	const routes = Object.entries(auto.routes || {}).map(([route, approvers]) => ({ route, approvers: asList(approvers) }));
	const exitApprovers = asList(auto.exitNode);

	const table = tableFor([
		{ key: "route", label: "Route", render: (row) => el("span", { class: "mono", text: row.route }) },
		{ key: "approvers", label: "Approvers", render: (row) => (row.approvers.length ? row.approvers.join(", ") : "—") },
	], routes, t("No auto-approved routes."), readOnly ? null : (row, anchor) => {
		editDeleteMenu(anchor,
			() => autoRouteDialog(row.route, row.approvers, ({ route, approvers }) => update((p) => {
				const nextAuto = { ...(p.autoApprovers || {}) };
				const nextRoutes = { ...(nextAuto.routes || {}) };
				delete nextRoutes[row.route];
				nextRoutes[route] = approvers;
				nextAuto.routes = nextRoutes;
				p.autoApprovers = normalizeAuto(nextAuto);
			})),
			() => update((p) => {
				const nextAuto = { ...(p.autoApprovers || {}) };
				const nextRoutes = { ...(nextAuto.routes || {}) };
				delete nextRoutes[row.route];
				nextAuto.routes = nextRoutes;
				p.autoApprovers = normalizeAuto(nextAuto);
			}),
		);
	});

	return [
		sectionHead(t("Auto approvers"), t("Routes and exit nodes approved without manual review."),
			readOnly ? null : addButton(t("Add route"), () => autoRouteDialog("", [], ({ route, approvers }) => update((p) => {
				const nextAuto = { ...(p.autoApprovers || {}) };
				nextAuto.routes = { ...(nextAuto.routes || {}), [route]: approvers };
				p.autoApprovers = normalizeAuto(nextAuto);
			})))),
		table,
		el("div", { class: "auto-exit" },
			el("span", { class: "dim", text: t("Exit node approvers") }),
			chips(exitApprovers),
			readOnly ? null : button(t("Edit"), {
				role: "tonal sm",
				iconName: "edit",
				onClick: () => autoExitDialog(exitApprovers, (list) => update((p) => {
					const nextAuto = { ...(p.autoApprovers || {}) };
					if (list.length) nextAuto.exitNode = list;
					else delete nextAuto.exitNode;
					p.autoApprovers = normalizeAuto(nextAuto);
				})),
			}),
		),
	];
}