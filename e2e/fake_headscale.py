#!/usr/bin/env python3
"""Stateful fake headscale CLI for the end-to-end UI tests."""
import json
import os
import sys
import time

STATE = os.environ["E2E_STATE"]
LOG = os.environ["E2E_LOG"]
args = sys.argv[1:]
while "--config" in args:
    i = args.index("--config")
    del args[i:i + 2]
with open(LOG, "a") as log:
    log.write(" ".join(args) + "\n")

with open(STATE) as f:
    state = json.load(f)


def save():
    with open(STATE, "w") as f:
        json.dump(state, f, indent=2)


def flag(name, default=None):
    if name in args:
        i = args.index(name)
        if i + 1 < len(args):
            return args[i + 1]
    return default


def has(name):
    return name in args


def multi(name):
    out = []
    i = 0
    while i < len(args):
        if args[i] == name and i + 1 < len(args):
            out.append(args[i + 1])
            i += 2
        else:
            i += 1
    return out


def positionals(flags):
    out = []
    skip = False
    for i, arg in enumerate(args):
        if skip:
            skip = False
            continue
        if arg in flags:
            skip = True
            continue
        if arg.startswith("-"):
            continue
        out.append(arg)
    return out


def out(value):
    print(json.dumps(value))


def timestamp(seconds):
    return {"seconds": int(seconds)}


def find_user(value):
    for user in state["users"]:
        if str(user["id"]) == str(value) or user["name"] == value:
            return user
    return None


def find_node(value):
    for node in state["nodes"]:
        if str(node["id"]) == str(value):
            return node
    return None


cmd = args[0] if args else ""
sub = args[1] if len(args) > 1 else ""

if cmd == "version":
    print("headscale version v0.29.7")
elif cmd == "nodes" and sub == "list":
    out(state["nodes"] or None)
elif cmd == "nodes" and sub == "rename":
    node = find_node(flag("-i"))
    node["given_name"] = positionals({"-i", "--identifier"})[-1]
    save()
elif cmd == "nodes" and sub == "delete":
    state["nodes"] = [n for n in state["nodes"] if str(n["id"]) != str(flag("-i"))]
    save()
elif cmd == "nodes" and sub == "expire":
    node = find_node(flag("-i"))
    if has("--disable"):
        node.pop("expiry", None)
    elif flag("-e"):
        node["expiry"] = timestamp(time.mktime(time.strptime(flag("-e")[:19], "%Y-%m-%dT%H:%M:%S")) - time.timezone)
    else:
        node["expiry"] = timestamp(time.time() - 60)
    save()
elif cmd == "nodes" and sub == "tag":
    node = find_node(flag("-i"))
    node["tags"] = multi("-t") or multi("--tags")
    save()
elif cmd == "nodes" and sub == "approve-routes":
    node = find_node(flag("-i"))
    routes = flag("-r") or ""
    node["approved_routes"] = [r for r in routes.split(",") if r]
    save()
elif cmd == "users" and sub == "list":
    out(state["users"] or None)
elif cmd == "users" and sub == "create":
    name = positionals({"--display-name", "-d", "--email", "-e", "--picture-url", "-p"})[-1]
    user = {"id": state["next_user"], "name": name, "created_at": timestamp(time.time())}
    state["next_user"] += 1
    if flag("--display-name") or flag("-d"):
        user["display_name"] = flag("--display-name") or flag("-d")
    if flag("--email") or flag("-e"):
        user["email"] = flag("--email") or flag("-e")
    state["users"].append(user)
    save()
elif cmd == "users" and sub == "destroy":
    state["users"] = [u for u in state["users"] if str(u["id"]) != str(flag("-i"))]
    save()
elif cmd == "users" and sub == "rename":
    user = find_user(flag("-i"))
    user["name"] = flag("--new-name") or flag("-r")
    save()
elif cmd == "auth" and sub == "register":
    user = find_user(flag("--user"))
    node = {
        "id": state["next_node"],
        "name": "e2e-node",
        "given_name": "e2e-node",
        "user": {"id": user["id"], "name": user["name"]},
        "ip_addresses": ["100.64.0.9"],
        "online": True,
        "last_seen": timestamp(time.time()),
        "created_at": timestamp(time.time()),
        "tags": [],
        "approved_routes": [],
        "available_routes": [],
        "subnet_routes": [],
    }
    state["next_node"] += 1
    state["nodes"].append(node)
    save()
    print("Node e2e-node registered")
elif cmd == "preauthkeys" and sub == "list":
    masked = []
    for key in state["keys"]:
        copy = dict(key)
        copy["key"] = key["key"][:18] + "-***"
        masked.append(copy)
    out(masked or None)
elif cmd == "preauthkeys" and sub == "create":
    user = find_user(flag("-u"))
    key_id = state["next_key"]
    state["next_key"] += 1
    full = "hskey-auth-e2e-secret-%d" % key_id
    key = {
        "id": key_id,
        "key": full,
        "user": {"id": user["id"], "name": user["name"]},
        "reusable": has("--reusable"),
        "ephemeral": has("--ephemeral"),
        "used": False,
        "expiration": timestamp(time.time() + 3600),
        "created_at": timestamp(time.time()),
        "acl_tags": multi("--tags"),
    }
    state["keys"].append(key)
    save()
    out({"id": key_id, "key": full})
elif cmd == "preauthkeys" and sub in ("expire", "delete"):
    state["keys"] = [k for k in state["keys"] if str(k["id"]) != str(flag("-i"))]
    save()
elif cmd == "policy" and sub == "get":
    print(state["policy"], end="")
elif cmd == "policy" and sub == "check":
    pass
elif cmd == "policy" and sub == "set":
    path = flag("-f")
    with open(path) as f:
        state["policy"] = f.read()
    save()
    print("Policy updated.")
else:
    print("fake headscale: unexpected: " + " ".join(args), file=sys.stderr)
    sys.exit(1)
