"""Exercise a packaged sidecar against a local YApi fixture, or serve the fixture for UI tests."""
import json
import os
from http.cookies import SimpleCookie
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import subprocess
import sys
import tempfile
from threading import Thread
from urllib.parse import parse_qs, urlsplit
from zipfile import ZipFile


class YApiFixture(ThreadingHTTPServer):
    def __init__(self):
        super().__init__(("127.0.0.1", 0), Routes)
        self.base = f"http://127.0.0.1:{self.server_port}"
        self.session = 0
        self.write_error = 0
        self.writes = []
        self.wiki = None
        self.groups = [
            {"_id": 769, "group_name": "个人空间", "type": "private"},
            {"_id": 781, "group_name": "示例分组", "type": "public"},
            {"_id": 781, "group_name": "示例分组", "type": "public"},
        ]
        self.projects = [
            {"_id": 10, "group_id": 769, "name": "订单", "basepath": "/v1"},
            {"_id": 11, "group_id": 900, "name": "其他分组"},
            {"_id": 12, "group_id": 781, "name": "业务项目", "basepath": "/business"},
            {"_id": 13, "group_id": 781, "name": "第二个项目"},
        ]
        self.category = {"_id": 20, "project_id": 10, "name": "订单查询"}
        self.business_category = {"_id": 22, "project_id": 12, "name": "业务接口"}
        self.docs = {
            31: {"_id": 31, "project_id": 10, "catid": 20, "status": "done", "title": "订单明细",
                 "path": "/orders/{id}", "method": "POST", "markdown": "**订单**", "desc": "<p><strong>订单</strong></p>",
                 "req_params": [{"name": "id", "desc": "订单号"}], "req_body_type": "form",
                 "req_body_form": [{"name": "file", "type": "file"}], "req_headers": [{"name": "X-Source", "value": "app"}],
                 "res_body": '{"success":true}', "res_body_type": "json", "tag": ["文档"]},
            32: {"_id": 32, "project_id": 11, "catid": 21, "title": "其他项目"},
            41: {"_id": 41, "project_id": 12, "catid": 22, "title": "业务详情",
                 "path": "/business/{id}", "method": "GET", "desc": "<p>业务说明</p>",
                 "req_query": [{"name": "include", "desc": "包含字段"}],
                 "res_body": '{"code":0}', "res_body_type": "json"},
        }
        for index in range(35):
            doc_id = 100 + index
            self.docs[doc_id] = {
                "_id": doc_id, "project_id": 12, "catid": 22, "title": f"业务接口 {index + 1}",
                "path": f"/business/example/{index + 1}", "method": "GET",
                "desc": f"<p>业务内容 {index + 1}</p>",
            }


class Routes(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def respond(self, data=None, code=0, message="成功", session=None):
        self.send_response(200)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        if session is not None:
            self.send_header("Set-Cookie", f"_yapi_token={session}; Path=/; HttpOnly")
        self.end_headers()
        self.wfile.write(json.dumps({"errcode": code, "errmsg": message, "data": data}).encode())

    def authenticated(self):
        cookie = SimpleCookie(self.headers.get("Cookie", "")).get("_yapi_token")
        if cookie and cookie.value == str(self.server.session):
            return True
        self.respond(code=40011, message="请登录")
        return False

    def do_GET(self):
        if not self.authenticated():
            return
        url = urlsplit(self.path)
        params = parse_qs(url.query)
        state = self.server
        if url.path == "/api/group/list":
            return self.respond(state.groups)
        if url.path == "/api/project/list" and params.get("group_id", [""])[0] in {"769", "781"}:
            return self.respond({"list": state.projects})
        if url.path == "/api/project/get":
            row = next((p for p in state.projects if str(p["_id"]) == params["id"][0]), None)
            categories = [c for c in (state.category, state.business_category)
                          if row and c["project_id"] == row["_id"]]
            return self.respond({**row, "cat": categories} if row else None)
        if url.path == "/api/interface/list_menu" and params.get("project_id") == ["13"]:
            return self.respond([])
        if url.path == "/api/interface/list_menu" and params.get("project_id", [""])[0] in {"10", "12"}:
            project_id = int(params["project_id"][0])
            category = state.category if project_id == 10 else state.business_category
            return self.respond([{**category, "list": [d for d in state.docs.values()
                                                       if d["project_id"] == project_id]}])
        if url.path=="/api/interface/list":
            assert params.get("page") and params["limit"][0].isdigit()
            return self.respond({"list":[{"_id":31,"project_id":10,"catid":20,"api_opened":True}]})
        if url.path == "/api/interface/get":
            return self.respond(state.docs.get(int(params["id"][0])))
        if url.path == "/api/plugin/wiki_desc/get" and params.get("project_id") == ["10"]:
            return self.respond(state.wiki)
        self.respond(code=404, message="未找到记录")

    def do_POST(self):
        payload = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        state = self.server
        if self.path == "/api/user/login":
            if payload != {"email": "demo@example.test", "password": "fixture-only"}:
                return self.respond(code=400, message="登录失败")
            state.session += 1
            return self.respond({"_id": 1}, session=state.session)
        if not self.authenticated():
            return
        state.writes.append((self.path, payload))
        if state.write_error:
            return self.respond(code=state.write_error, message="拒绝写入")
        if self.path == "/api/interface/add":
            doc_id = max(state.docs) + 1
            doc = {"status": "undone", **payload, "_id": doc_id}
            state.docs[doc_id] = doc
            return self.respond(doc)
        if self.path == "/api/interface/up":
            state.docs[payload["id"]].update({k: v for k, v in payload.items() if k != "id"})
            return self.respond({"nModified": 1})
        if self.path == "/api/plugin/wiki_desc/up":
            state.wiki = payload
            return self.respond({"ok": 1})
        self.respond(code=404)


def check(package_path, fixture, directory):
    with ZipFile(package_path) as package:
        manifest = json.loads(package.read("manifest.json"))
        binary = Path(directory) / Path(manifest["entrypoints"]["backend"]["executable"]).name
        binary.write_bytes(package.read(manifest["entrypoints"]["backend"]["executable"]))
        binary.chmod(0o755)
    conn = {"id": "test-yapi", "username": "demo@example.test", "connection_secrets": {"password": "fixture-only"},
            "external_config": {"group_url": fixture.base + "/group/769"}}
    with subprocess.Popen([str(binary)], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True, env={**os.environ,"DBX_PLUGIN_DATA_DIR":str(Path(directory)/"auth")}) as proc:
        sequence = 0

        def request(method, params):
            nonlocal sequence
            sequence += 1
            proc.stdin.write(json.dumps(dict(jsonrpc="2.0", id=sequence, method=method, params=params)) + "\n")
            proc.stdin.flush()
            reply = json.loads(proc.stdout.readline())
            assert reply["id"] == sequence, reply
            return reply

        def call(tool, args, expected_error=None, connection=conn):
            reply = request("mcp/call", {"tool": tool, "arguments": args, "lifecycle": {"connection": connection}})
            result = reply["result"]
            value = result["content"][0]["text"]
            if expected_error:
                assert result["isError"] and expected_error in value, reply
                return
            assert not result["isError"], reply
            return json.loads(value)

        try:
            init = request("plugin/initialize", {"host": {"protocolVersions": [1]}})["result"]
            assert init["protocolVersion"] == 1 and init["plugin"]["id"] == manifest["id"]
            declarations = next(c["tools"] for c in manifest["contributions"] if c["type"] == "mcp")
            tools = request("mcp/tools", {})["result"]["tools"]
            assert {t["name"] for t in tools} == declarations.keys()
            for t in tools:
                assert t["annotations"]["readOnlyHint"] == (declarations[t["name"]]["access"] == "read")

            assert "error" in request("connection/test", {"connection": {**conn, "connection_secrets": {"password": "bad"}}})
            assert request("connection/test", {"connection": conn})["result"]["success"]
            assert request("connection/connect", {"connection": conn})["result"]["success"]
            listing = request("yapi/list_projects", {"connectionId": conn["id"]})["result"]
            assert [p["_id"] for p in listing["projects"]] == [10]
            fixture.session += 1  # Expire the active cookie before a read.
            assert call("list_projects", {}) == listing
            groups = call("list_groups", {})
            assert [(g["_id"], g["name"]) for g in groups["groups"]] == [(769, "个人空间"), (781, "示例分组")]
            assert groups["default_group"] == 769
            assert [p["_id"] for p in call("list_projects", {"group_id": 781})["projects"]] == [12, 13]
            assert [p["_id"] for p in call("list_projects", {"group_id": 781, "keyword": "业务"})["projects"]] == [12]
            call("list_projects", {"group_id": 900}, "无法访问")
            cats = call("list_categories", {"project_id": 12})["categories"]
            assert len(cats)==1 and len(cats[0].pop("revision"))==64 and cats[0]==fixture.business_category
            assert call("list_interfaces", {"project_id": 12})["count"] == 36
            assert len(call("list_interfaces", {"project_id": 12, "page": 2, "limit": 30})["list"]) == 6
            business = call("get_interface", {"project_id": 12, "id": 41})
            assert business["req_query"][0]["desc"] == "包含字段" and business["res_body"] == '{"code":0}'
            project = {"project_id": 10}
            cats = call("list_categories", project)["categories"]
            assert len(cats)==1 and len(cats[0].pop("revision"))==64 and cats[0]==fixture.category
            context={"connectionId":conn["id"]}
            assert init["plugin"]["version"]==manifest["version"]=="0.2.0"
            policy=request("mcp/settings/get", context)["result"]["policy"]
            assert set(policy["allowedTools"])=={k for k,decl in declarations.items() if decl["access"]=="read"}
            call("update_interface",{**project,"id":31,"title":"fail"},"未授权")
            for internal in ("add_member","list_members","update_project_settings","render_markdown","interface_catalog"):
                call(internal,{},"未知")
            assert "error" in request("mcp/settings/set",{**context,"allowedTools":["add_member"],"enabled":True,"revision":0})
            assert request("mcp/settings/set",{**context,"allowedTools":list(declarations),"enabled":True,"revision":0})["result"]["policy"]["revision"]==1
            assert request("yapi/render_markdown",{**context,"markdown":"**预览**"})["result"]["desc"].strip()=="<p><strong>预览</strong></p>"
            catalog=request("yapi/interface_catalog",{**context,**project})["result"]
            assert catalog["categories"][0]["count"]==catalog["count"]==1 and catalog["list"][0]["api_opened"] is True
            assert call("list_interfaces", {**project, "keyword": "PoSt", "catid": 20})["count"] == 1
            assert call("list_interfaces", {**project, "page": 2, "limit": 1})["list"] == []
            call("list_interfaces", {"project_id": 11}, "无法访问")
            call("update_interface", {**project, "id": 32, "title": "out of scope"}, "不属于")
            call("create_interface", {**project, "catid": 21, "method": "GET", "title": "x", "path": "/x"}, "不属于")
            call("get_interface", {**project, "id": True}, "整数")
            assert fixture.writes == []
            call("update_interface", {"project_id": 12, "id": 41, "expected_revision": business["revision"],
                                      "title": "更新业务详情"})
            assert fixture.docs[41]["title"] == "更新业务详情"
            assert fixture.docs[41]["res_body"] == '{"code":0}'

            created = call("create_interface", {**project, "catid": 20, "title": "新文档", "path": "/new", "method": "get",
                                                "markdown": "# 初稿", "res_body": '{"ok":true}', "res_body_is_json_schema": False})
            target = {**project, "id": created["id"]}
            doc = call("get_interface", target)
            assert doc["method"] == "GET" and "<h1>初稿</h1>" in doc["desc"]
            call("update_interface", {**target, "expected_revision": doc["revision"], "markdown": "**第二版**"})
            assert set(fixture.writes[-1][1]) == {"id", "markdown", "desc"}
            assert call("get_interface", target)["res_body"] == '{"ok":true}'
            count = len(fixture.writes)
            call("update_interface", {**target, "expected_revision": doc["revision"], "title": "已过期"}, "已更新")
            call("update_interface", {**target, "title": "只读"}, "只读", {**conn, "read_only": True})
            assert len(fixture.writes) == count
            original = {**project, "id": 31}
            call("update_interface", {**original, "path": "/archive/{id}/{year}", "req_body_form": []})
            sent = fixture.writes[-1][1]
            assert sent["method"] == "POST" and sent["req_headers"] == [{"name": "X-Source", "value": "app"}]
            assert sent["req_params"] == [{"name": "id", "desc": "订单号"}, {"name": "year", "desc": ""}]
            assert sent["req_body_type"] == "form" and sent["req_body_form"] == []
            fixture.write_error = 40011
            count = len(fixture.writes)
            call("update_interface", {**target, "title": "过期请求"}, "已过期")
            assert len(fixture.writes) == count + 1
            fixture.write_error = 40033
            call("update_interface", {**target, "title": "无权写入"}, "拒绝写入")
            fixture.write_error = 0

            empty = call("get_project_wiki", project)
            assert not empty["exists"]
            call("save_project_wiki", {**project, "markdown": "## 项目说明", "expected_revision": empty["revision"]})
            wiki = call("get_project_wiki", project)
            assert wiki["exists"] and "<h2>项目说明</h2>" in wiki["desc"]
            call("save_project_wiki", {**project, "markdown": "新版", "expected_revision": wiki["revision"]})
            call("save_project_wiki", {**project, "markdown": "旧版", "expected_revision": wiki["revision"]}, "已更新")
            assert call("get_project_wiki", project)["markdown"] == "新版"
            entries = request("yapi/audit",context)["result"]["entries"]
            assert any(e.get("interface_id")==31 and e["success"] and e.get("revision")==1 for e in entries)
            assert any(e["tool"]=="create_interface" and e.get("interface_id")==created["id"] for e in entries)
            assert all(set(e)<={"time","tool","success","interface_id","project_id","revision"} for e in entries)
            call("update_interface",{**target,"title":"blocked"},"只读",{**conn,"external_config":{**conn["external_config"],"read_only":True}})
            assert request("connection/disconnect", {"connection": conn})["result"]["success"]
            assert "error" in request("yapi/list_projects", {"connectionId": conn["id"]})
        finally:
            proc.stdin.close()
            proc.wait(timeout=10)


if __name__ == "__main__":
    with YApiFixture() as fixture:
        if sys.argv[1:] == ["--serve"]:
            print(fixture.base, flush=True)
            fixture.serve_forever()
        else:
            Thread(target=fixture.serve_forever, daemon=True).start()
            try:
                with tempfile.TemporaryDirectory() as directory:
                    check(sys.argv[1], fixture, directory)
                print("PASS: packaged DBX handshake, multi-group navigation, nine tools and YApi document round trips")
            finally:
                fixture.shutdown()
