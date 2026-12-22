// The Rules tab of Access control: access rules, grants, SSH rules, hosts and
// auto approvers. Each table edits the shared policy object through update().
import { el } from "./dom.js";
import { t } from "./i18n.js";
import { badge } from "./tables.js";
import { accessRuleDialog, grantDialog } from "./acl-dialogs.js";
import { sshRuleDialog } from "./acl-dialogs2.js";
import { asList, addButton, sectionHead, tableFor, editDeleteMenu } from "./acl-ui.js";
import { renderHostsSection, renderAutoApproversSection } from "./view-acl-hosts.js";

export function renderRulesTab(state, policy, update) {
	const canManage = !state.readOnly;
	const known = [
		...Object.keys(policy.groups || {}),
		...Object.keys(policy.tagOwners || {}),
		...Object.keys(policy.hosts || {}),
		...(state.app.state.users || []).map((user) => `${user.name}@`),
	];

	const acls = asList(policy.acls);
	const aclsTable = tableFor([
		{ key: "action", label: "Action", render: (rule) => badge(rule.action || "accept", "accent") },
		{ key: "src", label: "Sources", render: (rule) => asList(rule.src).join(", ") || "—" },
		{ key: "dst", label: "Destinations", render: (rule) => asList(rule.dst).join(", ") || "—" },
	], acls, t("No access rules."), canManage ? (rule, anchor) => {
		const index = acls.indexOf(rule);
		editDeleteMenu(anchor,
			() => accessRuleDialog(rule, (next) => update((p) => {
				const list = [...asList(p.acls)];
				list[index] = next;
				p.acls = list;
			})),
			() => update((p) => {
				const list = [...asList(p.acls)];
				list.splice(index, 1);
				p.acls = list;
			}),
		);
	} : null);

	const grants = asList(policy.grants);
	const grantsTable = tableFor([
		{ key: "src", label: "Sources", render: (grant) => asList(grant.src).join(", ") || "—" },
		{ key: "dst", label: "Destinations", render: (grant) => asList(grant.dst).join(", ") || "—" },
		{ key: "ip", label: "Ports", render: (grant) => asList(grant.ip).join(", ") || "—" },
		{ key: "via", label: "Via", render: (grant) => asList(grant.via).join(", ") || "—" },
		{ key: "app", label: "App", render: (grant) => (grant.app ? badge(t("present"), "violet") : "—") },
	], grants, t("No grants."), canManage ? (grant, anchor) => {
		const index = grants.indexOf(grant);
		editDeleteMenu(anchor,
			() => grantDialog(grant, (next) => update((p) => {
				const list = [...asList(p.grants)];
				list[index] = next;
				p.grants = list;
			})),
			() => update((p) => {
				const list = [...asList(p.grants)];
				list.splice(index, 1);
				p.grants = list;
			}),
		);
	} : null);

	const sshRules = asList(policy.ssh);
	const sshTable = tableFor([
		{ key: "action", label: "Action", render: (rule) => badge(rule.action || "accept", "accent") },
		{ key: "src", label: "Sources", render: (rule) => asList(rule.src).join(", ") || "—" },
		{ key: "dst", label: "Destinations", render: (rule) => asList(rule.dst).join(", ") || "—" },
		{ key: "users", label: "Users", render: (rule) => asList(rule.users).join(", ") || "—" },
		{ key: "check", label: "Check period", render: (rule) => rule.checkPeriod || "—" },
	], sshRules, t("No SSH rules."), canManage ? (rule, anchor) => {
		const index = sshRules.indexOf(rule);
		editDeleteMenu(anchor,
			() => sshRuleDialog(rule, (next) => update((p) => {
				const list = [...asList(p.ssh)];
				list[index] = next;
				p.ssh = list;
			})),
			() => update((p) => {
				const list = [...asList(p.ssh)];
				list.splice(index, 1);
				p.ssh = list;
			}),
		);
	} : null);

	return el("div", { class: "stack" },
		known.length ? el("p", { class: "hint", text: t("Known names: {{.Names}}", { Names: known.join(", ") }) }) : null,
		sectionHead(t("Access rules"), t("Traffic from sources to destinations."),
			canManage ? addButton(t("Add rule"), () => accessRuleDialog(null, (next) => update((p) => { p.acls = [...asList(p.acls), next]; }))) : null),
		aclsTable,
		sectionHead(t("Grants"), t("Access rules with IPs, via routers and app capabilities."),
			canManage ? addButton(t("Add grant"), () => grantDialog(null, (next) => update((p) => { p.grants = [...asList(p.grants), next]; }))) : null),
		grantsTable,
		sectionHead(t("SSH rules"), t("Which users may open SSH to which machines."),
			canManage ? addButton(t("Add SSH rule"), () => sshRuleDialog(null, (next) => update((p) => { p.ssh = [...asList(p.ssh), next]; }))) : null),
		sshTable,
		...renderHostsSection(policy, update, state.readOnly),
		...renderAutoApproversSection(policy, update, state.readOnly),
	);
}
