"""Drive the packaged UI and native executable together using a loopback YApi fixture."""
import json
import os
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
from threading import Thread
from urllib.parse import urlsplit, parse_qs
from zipfile import ZipFile

from roundtrip import Routes, YApiFixture

CATEGORIES = [
    ("订单查询", "按订单编号、条件或分页获取订单及明细"),
    ("订单操作", "提交、取消与更新订单"),
    ("发货与物流", "查询配送轨迹和物流单据"),
    ("售后管理", "创建及查询售后申请"),
    ("统计报表", "订单趋势与明细导出"),
]
INTERFACES = [
    ("分页查询订单", "POST", "/orders/page", 0, "核心"),
    ("获取订单详情", "GET", "/orders/{id}", 0, "核心"),
    ("查询订单状态", "GET", "/orders/{id}/status", 0, "移动端"),
    ("提交订单", "POST", "/orders", 1, "核心"),
    ("更新收货地址", "PUT", "/orders/{id}/address", 1, "移动端"),
    ("取消订单", "POST", "/orders/{id}/cancel", 1, "核心"),
    ("添加订单备注", "POST-COMMENT", "/orders/{id}/comment", 1, ""),
    ("获取物流轨迹", "GET", "/shipments/{id}/events", 2, "移动端"),
    ("生成电子面单", "POST", "/shipments/label", 2, "仓储"),
    ("提交售后申请", "POST", "/refunds", 3, "核心"),
    ("查询售后进度", "GET", "/refunds/{id}", 3, ""),
    ("获取订单趋势", "GET", "/reports/trends", 4, "报表"),
    ("导出订单明细", "POST", "/reports/export", 4, "报表"),
]


def schema(properties):
    return json.dumps(dict(type="object", properties=properties, required=[next(iter(properties))]), ensure_ascii=False)


def setup(state):
    state.RequestHandlerClass = Demo
    state.groups[1].update(group_name="交易平台", role="owner", uid=1)
    state.cats = [dict(_id=22 + i, name=n, desc=d, project_id=12) for i, (n, d) in enumerate(CATEGORIES)]
    state.projects[2].update(name="订单服务", uid=1, role="owner", cat=state.cats, basepath="/v1",
        desc="订单查询、发货与售后接口", project_type="private", is_json5=True,
        env=[dict(name="本地开发", domain="http://localhost:8080"), dict(name="测试环境", domain="https://demo.example.test")],
        tag=[dict(name=n, desc=n+"接口") for n in ["核心","移动端","仓储","报表"]])
    state.projects[3].update(name="库存服务", uid=1, role="owner", cat=[], desc="可售量和库存调整", project_type="public")
    state.docs = {}
    for i, (title, method, path, cat, tag) in enumerate(INTERFACES):
        state.docs[100+i] = dict(_id=100+i, project_id=12, catid=22+cat, title=title, method=method, path=path,
            status="undone" if i in (4, 8, 11) else "done", tag=[tag] if tag else [], api_opened=i in (1,2,7),
            up_time=1784009000-i*132311, add_time=1781131000, username="示例用户", uid=1)
    state.docs[100].update(
        markdown="按下单时间倒序返回当前用户的订单。", desc="<p>按下单时间倒序返回当前用户的订单。</p>",
        req_headers=[dict(name="Content-Type", value="application/json", required="1", desc="请求格式")],
        req_body_type="json", req_body_is_json_schema=True, req_body_other=schema({
            "page": dict(type="integer", description="页码，从 1 开始", example=1),
            "pageSize": dict(type="integer", description="每页数量", default=20),
            "status": dict(type="string", description="订单状态", enum=["created", "paid", "shipped"])}),
        res_body_type="json", res_body_is_json_schema=True, res_body=schema({
            "total": dict(type="integer", description="订单总数"),
            "items": dict(type="array", description="订单列表", items=dict(type="object", properties={
                "id": dict(type="string", description="订单编号"),
                "amount": dict(type="number", description="实付金额")}))}))


class Demo(Routes):
    def do_GET(self):
        target = urlsplit(self.path)
        query = parse_qs(target.query)
        if not self.authenticated():
            return
        if target.path == "/api/group/get":
            return self.respond(next((g for g in self.server.groups if str(g["_id"]) == query["id"][0]), None))
        if target.path == "/api/project/get" and query.get("id") == ["12"]:
            return self.respond(self.server.projects[2])
        if target.path == "/api/interface/list_menu" and query.get("project_id") == ["12"]:
            return self.respond([{**c,"list":[{k:v for k,v in d.items() if k!="api_opened"}
                    for d in self.server.docs.values() if d["catid"]==c["_id"]]} for c in self.server.cats])
        if target.path == "/api/interface/list":
            return self.respond({"list": list(self.server.docs.values())})
        if target.path in ("/api/group/get_member_list", "/api/project/get_member_list"):
            return self.respond([dict(uid=uid, username=name, role=role, email=f"user{uid}@example.test",
                              add_time=1776000000+uid*159701, email_notice=uid<3)
                              for uid,name,role in [(1,"林晓","owner"),(2,"陈晨","dev"),(3,"杨青","guest")]])
        if target.path == "/api/log/list":
            return self.respond(dict(total=1, list=[dict(type="project", typeid=12, content="<b>林晓</b> 更新了订单文档", add_time=1784009000)]))
        if target.path == "/api/plugin/wiki_desc/get":
            return self.respond(dict(project_id=12, desc="<p>服务简介</p>", markdown="服务简介"))
        super().do_GET()

    def do_POST(self):
        if self.path == "/api/user/login":
            self.rfile.read(int(self.headers["Content-Length"]))
            return self.respond({"_id":1}, session=1)
        super().do_POST()


def bridge(directory):
    fixture = YApiFixture()
    fixture.session = 1
    setup(fixture)
    Thread(target=fixture.serve_forever, daemon=True).start()
    with ZipFile(sys.argv[1]) as package:
        manifest = json.loads(package.read("manifest.json"))
        exe = Path(package.extract(manifest["entrypoints"]["backend"]["executable"], directory))
        exe.chmod(0o755)
        for path in package.namelist():
            if path.startswith("ui/"):
                package.extract(path, directory)
    with subprocess.Popen([str(exe)], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True,
            env={**os.environ, "DBX_PLUGIN_DATA_DIR":str(directory/"local")}) as proc:
        def send(method, params):
            proc.stdin.write(json.dumps(dict(id=1,jsonrpc="2.0",method=method,params=params))+"\n")
            proc.stdin.flush()
            return json.loads(proc.stdout.readline())
        try:
            send("plugin/initialize",{"host":{"protocolVersions":[1]}})
            for name in ["sample","readonly"]:
                conn=dict(id=name, username="offline@example.test", password="demo", read_only=name=="readonly",
                          external_config={"group_url":fixture.base+"/group/769"})
                assert send("connection/connect",{"connection":conn})["result"]["success"]
            print(json.dumps({"entry":(directory/"ui/index.html").as_uri(),"base":fixture.base}), flush=True)
            for line in sys.stdin:
                request=json.loads(line)
                print(json.dumps(send(**request)),flush=True)
        finally:
            proc.stdin.close()
            fixture.shutdown()
            fixture.server_close()


if __name__ == "__main__":
    with TemporaryDirectory() as tmp:
        bridge(Path(tmp))
