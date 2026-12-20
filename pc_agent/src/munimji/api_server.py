"""MunimJi v2.1.0 HTTP API implementing all 11 new v2.1 endpoints + core sync/print/OCR endpoints."""
from __future__ import annotations
import json
import os
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from typing import Any, Callable
from urllib.parse import urlparse, parse_qs

from . import __version__
from .paise import chunk_date_range_monthly
from .shards import ShardManager
from .profiles import BusinessProfileEngine
from .staging import StagingGate
from .tdl_scanner import scan_tdl_folder, generate_helper_tdl
from .tally_xml import load_udf_registry
from .reports import build_gstr1, export_gstr1_csv, build_trial_balance, build_trading_pnl_bs, build_aging
from .ocr_scanner import parse_bank_csv, parse_purchase_bill_text, reconcile_bank_statement

class MunimJiService:
    """Core decoupled service layer used by both stdlib HTTP server and FastAPI."""

    def __init__(self, data_dir: str | Path, config_dir: str | Path | None = None, tally_sender: Callable[[str], str] | None = None):
        self.shards = ShardManager(data_dir)
        cfg_dir = Path(config_dir) if config_dir else Path(__file__).resolve().parents[3] / "config"
        self.config_dir = cfg_dir
        self.profiles = BusinessProfileEngine(self.shards, cfg_dir / "business_types_config.json" if (cfg_dir / "business_types_config.json").exists() else None)
        self.staging = StagingGate(self.shards)
        self.udf_registry_path = cfg_dir / "udf_registry.json"
        self.tally_sender = tally_sender or self._default_tally_sender

    @staticmethod
    def _default_tally_sender(xml_payload: str) -> str:
        import urllib.request
        url = os.environ.get("TALLY_XML_URL", "http://127.0.0.1:9000")
        req = urllib.request.Request(url, data=xml_payload.encode("utf-8"), headers={"Content-Type": "application/xml"})
        with urllib.request.urlopen(req, timeout=int(os.environ.get("TALLY_TIMEOUT_SECONDS", "60"))) as resp:
            return resp.read().decode("utf-8", errors="replace")

    def dispatch(self, method: str, path: str, query: dict[str, list[str]], body: dict[str, Any] | None) -> tuple[int, dict[str, Any]]:
        b = body or {}
        fy = (query.get("fy") or [None])[0]
        state_code = (query.get("state_code") or ["24"])[0]
        try:
            if method == "GET" and path == "/health":
                return 200, {"status": "ok", "version": __version__, "engine": "int64_paise_v2.1"}

            # 1. GET /api/v2/business-profiles
            if method == "GET" and path == "/api/v2/business-profiles":
                return 200, self.profiles.list_presets()

            # 2. POST /api/v2/business-profiles/apply
            if method == "POST" and path == "/api/v2/business-profiles/apply":
                res = self.profiles.apply_profile(
                    company_name=b["company_name"],
                    preset_id=b["preset_id"],
                    hybrid_modes=b.get("hybrid_modes", []),
                    gstin=b.get("gstin", ""),
                    state_code=b.get("state_code", "24"),
                    books_from=b.get("books_from", "20200401"),
                    company_id=b.get("company_id", "default"),
                )
                return 200, res

            # 3. POST /api/v2/tdl/scan
            if method == "POST" and path == "/api/v2/tdl/scan":
                folder = b.get("folder") or os.environ.get("MUNIMJI_TDL_SOURCE_DIR", "./tdl_sources")
                res = scan_tdl_folder(folder)
                res["helper_tdl"] = generate_helper_tdl(res["udfs"])
                return 200 if not res["conflicts"] else 409, res

            # 4. GET /api/v2/tdl/registry
            if method == "GET" and path == "/api/v2/tdl/registry":
                reg = load_udf_registry(self.udf_registry_path if self.udf_registry_path.exists() else None)
                udfs = list(reg.values())
                return 200, {"version": __version__, "count": len(udfs), "udfs": udfs, "helper_tdl": generate_helper_tdl(udfs)}

            # 5. GET /api/v2/reports/gstr1
            if method == "GET" and path == "/api/v2/reports/gstr1":
                rep = build_gstr1(self.shards, fy_label=fy, company_state=state_code)
                if (query.get("format") or [""])[0].lower() == "csv":
                    return 200, {"format": "csv", "csv": export_gstr1_csv(rep), "is_portal_ready": rep["is_portal_ready"]}
                return 200, rep

            # 6. GET /api/v2/reports/pnl-trading
            if method == "GET" and path == "/api/v2/reports/pnl-trading":
                cs = int((query.get("closing_stock_paise") or ["0"])[0])
                return 200, build_trading_pnl_bs(self.shards, fy_label=fy, closing_stock_paise=cs)

            # 7. GET /api/v2/reports/trial-balance
            if method == "GET" and path == "/api/v2/reports/trial-balance":
                return 200, build_trial_balance(self.shards, fy_label=fy)

            # 8. POST /api/v2/brs/reconcile
            if method == "POST" and path == "/api/v2/brs/reconcile":
                parsed_stmt = parse_bank_csv(b["csv_text"], b.get("opening_paise"), b.get("closing_paise"))
                brs = reconcile_bank_statement(self.shards, b["account_name"], parsed_stmt["transactions"], fy_label=b.get("fy"))
                return 200, {"statement": parsed_stmt, "reconciliation": brs}

            # 9. GET /api/v2/shards
            if method == "GET" and path == "/api/v2/shards":
                shards = self.shards.list_shards()
                return 200, {"count": len(shards), "shards": shards}

            # 10. POST /api/v2/shards/archive
            if method == "POST" and path == "/api/v2/shards/archive":
                return 200, self.shards.archive_shard(b["fy_label"])

            # 11. POST /api/v2/staging/confirm
            if method == "POST" and path == "/api/v2/staging/confirm":
                res = self.staging.confirm_and_push(
                    client_tx_id=b["client_tx_id"],
                    owner_approved=bool(b.get("owner_approved", False)),
                    backup_confirmed=bool(b.get("backup_confirmed", False)),
                    tally_sender=self.tally_sender,
                )
                return 200 if res["status"] == "TALLY_IMPORTED" else 422, res

            # Supporting core endpoints
            if method == "GET" and path == "/api/v2/reports/aging":
                return 200, build_aging(self.shards, fy_label=fy)
            if method == "GET" and path == "/api/v2/vouchers":
                vt = (query.get("type") or [None])[0]
                return 200, {"vouchers": self.shards.list_vouchers(fy_label=fy, voucher_type=vt)}
            if method == "POST" and path == "/api/v2/staging/submit":
                res = self.staging.submit_draft(b["company_name"], b["voucher"], b.get("created_by", "mobile_owner"), b.get("source", "mobile"), bool(b.get("submit_for_pc_review", True)))
                return 201, res
            if method == "GET" and path == "/api/v2/staging":
                st = (query.get("status") or [None])[0]
                return 200, {"items": self.staging.list_items(status=st)}
            if method == "POST" and path == "/api/v2/ocr/purchase-bill":
                return 200, parse_purchase_bill_text(b["text"], set(b.get("existing_bill_nos", [])))
            if method == "GET" and path == "/api/v2/sync/plan":
                start = (query.get("from") or ["20240401"])[0]
                end = (query.get("to") or ["20261220"])[0]
                return 200, {"windows": chunk_date_range_monthly(start, end)}

            return 404, {"error": f"Route not found: {method} {path}"}
        except PermissionError as exc:
            return 403, {"error": str(exc)}
        except KeyError as exc:
            return 404, {"error": str(exc)}
        except (ValueError, FileNotFoundError) as exc:
            return 400, {"error": str(exc)}

def make_stdlib_server(host: str, port: int, service: MunimJiService) -> ThreadingHTTPServer:
    class Handler(BaseHTTPRequestHandler):
        def _send(self, code: int, payload: dict[str, Any]) -> None:
            raw = json.dumps(payload).encode("utf-8")
            self.send_response(code)
            self.send_header("Content-Type", "application/json; charset=utf-8")
            self.send_header("Content-Length", str(len(raw)))
            self.send_header("Access-Control-Allow-Origin", "*")
            self.send_header("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
            self.send_header("Access-Control-Allow-Headers", "Content-Type, Authorization")
            self.end_headers()
            self.wfile.write(raw)

        def do_OPTIONS(self) -> None:
            self._send(200, {"ok": True})

        def do_GET(self) -> None:
            parsed = urlparse(self.path)
            code, payload = service.dispatch("GET", parsed.path, parse_qs(parsed.query), None)
            self._send(code, payload)

        def do_POST(self) -> None:
            parsed = urlparse(self.path)
            length = int(self.headers.get("Content-Length", "0"))
            raw = self.rfile.read(length) if length > 0 else b"{}"
            body = json.loads(raw.decode("utf-8") or "{}")
            code, payload = service.dispatch("POST", parsed.path, parse_qs(parsed.query), body)
            self._send(code, payload)

        def log_message(self, format: str, *args: Any) -> None:
            return

    return ThreadingHTTPServer((host, port), Handler)

def create_fastapi_app(data_dir: str | Path = "./data"):
    """Optional FastAPI ASGI wrapper (FastAPI 0.168+ / Pydantic 2.14+ on PC deployments)."""
    from fastapi import FastAPI, Request
    from fastapi.responses import JSONResponse
    app = FastAPI(title="MunimJi v2.1.0 PC Sync Agent", version=__version__)
    svc = MunimJiService(data_dir)

    @app.api_route("/{full_path:path}", methods=["GET", "POST"])
    async def proxy(full_path: str, request: Request):
        path = "/" + full_path
        query = {k: [v] for k, v in request.query_params.items()}
        body = await request.json() if request.method == "POST" else None
        code, data = svc.dispatch(request.method, path, query, body)
        return JSONResponse(status_code=code, content=data)

    return app
