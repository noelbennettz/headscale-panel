// The shell's navigation: which view a URL names, the sidebar drawn from it,
// and the pushState navigation every link inside the panel goes through.
import { t } from "./i18n.js";
import { el, icon } from "./dom.js";

export const BASE = document.documentElement.dataset.base || "";

const NAV = [
	{ view: "overview", path: "", label: "Overview", icon: "gauge" },
	{ view: "machines", path: "machines", label: "Machines", icon: "server", perm: "nodes.view" },
	{ view: "users", path: "users", label: "Users", icon: "users", perm: "headscale_users.view" },
	{ view: "acl", path: "access-control", label: "Access control", icon: "shield", perm: "policy.view" },
	{ view: "dns", path: "dns", label: "DNS", icon: "globe", perm: "dns.view" },
	{ view: "keys", path: "auth-keys", label: "Auth keys", icon: "key", perm: "keys.view" },
	{ section: "Settings" },
	{ view: "settings", path: "settings", label: "Settings", icon: "settings", perm: "settings.view" },
	{ view: "account", path: "account", label: "My account", icon: "user" },
	{ section: "Administration" },
	{ view: "accounts", path: "panel-users", label: "Panel users", icon: "lock", perm: "accounts.manage" },
	{ view: "ai", path: "ai", label: "AI access", icon: "robot", perm: "accounts.manage" },
];

export const VIEW_PERMISSIONS = Object.fromEntries(
	NAV.filter((item) => item.view && item.perm).map((item) => [item.view, item.perm]),
);

export function resolve(pathname) {
	let rest = pathname.startsWith(BASE) ? pathname.slice(BASE.length) : pathname;
	rest = rest.replace(/^\/+|\/+$/g, "");
	if (rest === "") return "overview";
	const head = rest.split("/")[0];
	for (const item of NAV) {
		if (item.path === head && item.view) return item.view;
	}
	return "missing";
}

export function href(view) {
	const entry = NAV.find((item) => item.view === view);
	return entry && entry.path ? `${BASE}/${entry.path}` : `${BASE}/`;
}

export function navigate(path, { replace = false } = {}) {
	if (path === window.location.pathname + window.location.search) return;
	if (replace) window.history.replaceState({}, "", path);
	else window.history.pushState({}, "", path);
	window.dispatchEvent(new PopStateEvent("popstate"));
}

export function renderNav(container, current, counts = {}, permissions = []) {
	container.replaceChildren();
	const allowed = (item) => !item.perm || permissions.includes(item.perm);
	for (let i = 0; i < NAV.length; i++) {
		const item = NAV[i];
		if (item.section) {
			let hasVisible = false;
			for (let j = i + 1; j < NAV.length && !NAV[j].section; j++) {
				if (allowed(NAV[j])) {
					hasVisible = true;
					break;
				}
			}
			if (hasVisible) container.append(el("div", { class: "nav-label", text: t(item.section) }));
			continue;
		}
		if (!allowed(item)) continue;
		const link = el("a", {
			class: `nav-item${item.view === current ? " active" : ""}`,
			href: href(item.view),
			"aria-current": item.view === current ? "page" : null,
		});
		link.append(icon(item.icon), el("span", { text: t(item.label) }));
		if (counts[item.view] != null && counts[item.view] !== 0) {
			link.append(el("span", { class: "nav-count", text: String(counts[item.view]) }));
		}
		container.append(link);
	}
}

export function setTitle(text) {
	const node = document.getElementById("view-title");
	if (node) node.textContent = text;
}

// wireLinks makes every same-origin link under the hidden prefix a panel
// navigation, so the browser's back button and bookmarks keep working without
// a full page load.
export function wireLinks(root) {
	root.addEventListener("click", (event) => {
		const link = event.target.closest && event.target.closest("a[href]");
		if (!link) return;
		if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || event.button !== 0) return;
		const url = new URL(link.href, window.location.href);
		if (url.origin !== window.location.origin) return;
		if (!url.pathname.startsWith(BASE + "/")) return;
		// Logout is a real navigation: the server clears the cookie and
		// redirects to the login page.
		if (url.pathname === BASE + "/logout") return;
		event.preventDefault();
		navigate(url.pathname + url.search);
	});
}

export function wireTheme() {
	const button = document.getElementById("theme");
	if (!button) return;
	button.addEventListener("click", () => {
		const next = document.documentElement.dataset.theme === "dark" ? "light" : "dark";
		document.documentElement.dataset.theme = next;
		try {
			localStorage.setItem("theme", next);
		} catch {}
		const meta = document.querySelector('meta[name="theme-color"]');
		if (meta) meta.content = next === "dark" ? "#000000" : "#ffffff";
	});
}

export function wireMobile() {
	const toggle = document.getElementById("nav-toggle");
	const sidebar = document.getElementById("sidebar");
	if (!toggle || !sidebar) return;
	const close = () => {
		delete document.body.dataset.nav;
		toggle.setAttribute("aria-expanded", "false");
	};
	toggle.addEventListener("click", (event) => {
		event.stopPropagation();
		if (document.body.dataset.nav === "open") {
			close();
			return;
		}
		document.body.dataset.nav = "open";
		toggle.setAttribute("aria-expanded", "true");
	});
	document.addEventListener("click", (event) => {
		if (document.body.dataset.nav !== "open") return;
		if (sidebar.contains(event.target) || toggle.contains(event.target)) return;
		close();
	});
	sidebar.addEventListener("click", (event) => {
		if (event.target.closest && event.target.closest("a.nav-item")) close();
	});
	window.addEventListener("popstate", close);
	return close;
}
