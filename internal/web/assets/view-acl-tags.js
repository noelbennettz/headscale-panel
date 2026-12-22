// The Tags & groups tab of Access control: groups and tagOwners.
import { el } from "./dom.js";
import { t } from "./i18n.js";
import { chips } from "./ui.js";
import { groupDialog, tagDialog } from "./acl-dialogs2.js";
import { asList, addButton, sectionHead, tableFor, editDeleteMenu } from "./acl-ui.js";

export function renderTagsTab(state, policy, update) {
	const canManage = !state.readOnly;
	const groups = Object.entries(policy.groups || {}).map(([name, members]) => ({ name, members: asList(members) }));
	const groupsTable = tableFor([
		{ key: "name", label: "Group", render: (group) => el("span", { class: "mono", text: group.name }) },
		{ key: "members", label: "Members", render: (group) => chips(group.members) },
	], groups, t("No groups."), canManage ? (group, anchor) => {
		editDeleteMenu(anchor,
			() => groupDialog(group.name, group.members, ({ name, members }) => update((p) => {
				const next = { ...(p.groups || {}) };
				delete next[group.name];
				next[name] = members;
				p.groups = next;
			})),
			() => update((p) => {
				const next = { ...(p.groups || {}) };
				delete next[group.name];
				p.groups = next;
			}),
		);
	} : null);

	const nodes = state.app.state.nodes || [];
	const tags = Object.entries(policy.tagOwners || {}).map(([name, owners]) => ({
		name,
		owners: asList(owners),
		machines: nodes.filter((node) => (node.tags || []).includes(name)).length,
	}));
	const tagsTable = tableFor([
		{ key: "name", label: "Tag", render: (tag) => el("span", { class: "mono", text: tag.name }) },
		{ key: "owners", label: "Owners", render: (tag) => chips(tag.owners) },
		{ key: "machines", label: "Machines", render: (tag) => String(tag.machines) },
	], tags, t("No tags."), canManage ? (tag, anchor) => {
		editDeleteMenu(anchor,
			() => tagDialog(tag.name, tag.owners, ({ name, owners }) => update((p) => {
				const next = { ...(p.tagOwners || {}) };
				delete next[tag.name];
				next[name] = owners;
				p.tagOwners = next;
			})),
			() => update((p) => {
				const next = { ...(p.tagOwners || {}) };
				delete next[tag.name];
				p.tagOwners = next;
			}),
		);
	} : null);

	return el("div", { class: "stack" },
		el("p", { class: "hint", text: t("Tags must be declared here before rules can match them; groups collect users (alice@) and tags for rules.") }),
		sectionHead(t("Groups"), t("Named sets of users and tags used in rules."),
			canManage ? addButton(t("Add group"), () => groupDialog("", [], ({ name, members }) => update((p) => {
				p.groups = { ...(p.groups || {}), [name]: members };
			}))) : null),
		groupsTable,
		sectionHead(t("Tags"), t("Who may assign each tag; machines carrying it are counted."),
			canManage ? addButton(t("Add tag"), () => tagDialog("", [], ({ name, owners }) => update((p) => {
				p.tagOwners = { ...(p.tagOwners || {}), [name]: owners };
			}))) : null),
		tagsTable,
	);
}
