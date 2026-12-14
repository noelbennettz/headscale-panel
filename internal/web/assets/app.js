// The shell: loads the server state once, routes through the sidebar views,
// and refreshes after every change so two pages never disagree about a node.
import { el, button, snack } from "./dom.js";
import { t } from "./i18n.js";
import { api } from "./api.js";
import * as router from "./router.js";
import { renderOverview } from "./view-overview.js";
import { renderMachines } from "./view-machines.js";
import { renderUsers } from "./view-users.js";
import { renderACL } from "./view-acl.js";
import { renderDNS } from "./view-dns.js";
import { renderKeys } from "./view-keys.js";
import { renderSettings } from "./view-settings.js";

const app = {
	state: { nodes: [], users: [], keys: [], meta: {} },

	async load() {
		const [meta, nodes, users, keys] = await Promise.all([
			api("/meta"),
			api("/nodes"),
			api("/users"),
			api("/keys"),
		]);
		this.state = {
			meta: meta || {},
			nodes: (nodes && nodes.nodes) || [],
			users: (users && users.users) || [],
			keys: (keys && keys.keys) || [],
		};
	},

	async refresh() {
		await this.load();
		await render();
	},
};

const titles = {
	overview: "Overview",
	machines: "Machines",
	users: "Users",
	acl: "Access control",
	dns: "DNS",
	keys: "Auth keys",
	settings: "Settings",
	missing: "Not found",
};

const builders = {
	overview: renderOverview,
	machines: renderMachines,
	users: renderUsers,
	acl: renderACL,
	dns: renderDNS,
	keys: renderKeys,
	settings: renderSettings,
};

let renderSequence = 0;

async function render() {
	const sequence = ++renderSequence;
	const view = router.resolve(window.location.pathname);
	const main = document.getElementById("main");
	router.renderNav(document.getElementById("nav"), view, {
		machines: app.state.nodes.length,
		users: app.state.users.length,
		keys: app.state.keys.filter((key) => !key.used && (key.expiration === 0 || key.expiration * 1000 > Date.now())).length,
	});
	router.setTitle(t(titles[view] || titles.missing));

	const builder = builders[view];
	let content;
	if (!builder) {
		content = el("div", { class: "empty" },
			el("h3", { text: t("This page does not exist.") }),
			el("p", { text: t("Use the sidebar to go back to a page that does.") }),
			button(t("Overview"), { role: "filled", onClick: () => router.navigate(router.href("overview")) }),
		);
	} else {
		try {
			content = await builder(app);
		} catch (err) {
			content = el("div", { class: "notice", text: err.message });
		}
	}
	if (sequence !== renderSequence) return;
	main.replaceChildren(content);
	main.setAttribute("aria-busy", "false");
}

function showLoadError(err) {
	const main = document.getElementById("main");
	main.replaceChildren(el("div", { class: "empty" },
		el("h3", { text: t("Cannot reach headscale.") }),
		el("p", { text: err.message || t("The headscale command failed.") }),
		button(t("Retry"), {
			role: "filled",
			onClick: async () => {
				try {
					await app.load();
					await render();
				} catch (next) {
					showLoadError(next);
				}
			},
		}),
	));
	main.setAttribute("aria-busy", "false");
}

async function start() {
	router.wireTheme();
	router.wireLinks(document);
	router.wireMobile();
	const refresh = document.getElementById("refresh");
	if (refresh) {
		refresh.addEventListener("click", async () => {
			try {
				await app.refresh();
				snack(t("Refreshed."));
			} catch (err) {
				snack(err.message, { bad: true });
			}
		});
	}
	window.addEventListener("popstate", () => render());
	try {
		await app.load();
	} catch (err) {
		showLoadError(err);
		return;
	}
	await render();
}

start();
