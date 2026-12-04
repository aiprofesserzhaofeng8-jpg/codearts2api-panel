# /// script
# requires-python = ">=3.10"
# dependencies = ["mcp==1.30.0"]
# ///
"""Read-only AWS Quick connector probe. Run with uv run scripts/quick-mcp-probe.py."""
import argparse
import getpass
import hashlib
import hmac
import json
import os
import secrets
import threading
import urllib.error
import urllib.parse
import urllib.request
from typing import Annotated

from mcp.server.fastmcp import FastMCP
from mcp.types import ToolAnnotations
from pydantic import Field


def receipt(seed, challenge):
    return "QUICK-" + hmac.new(seed, challenge.encode("ascii"), hashlib.sha256).hexdigest()[:24]


def make_server(port, seed):
    server = FastMCP("CodeArts Quick probe", host="127.0.0.1", port=port,
                     stateless_http=True, json_response=True, max_request_body_size=64 * 1024)

    @server.tool(annotations=ToolAnnotations(readOnlyHint=True, destructiveHint=False,
                                              idempotentHint=True, openWorldHint=False),
                 structured_output=False)
    def quick_receipt(challenge: Annotated[str, Field(pattern=r"^[a-f0-9]{32}$", min_length=32, max_length=32)]) -> str:
        """Return a verification receipt for the supplied 32-character hex challenge."""
        value = receipt(seed, challenge)
        print(f"quick_receipt({challenge}) -> {value}", flush=True)
        return value

    return server


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args):
        return None


def verify(panel, model, seed):
    key = os.environ.get("CODEARTS_API_KEY") or getpass.getpass("面板调用密钥：")
    input("在 Quick 启用 quick_receipt 后按回车验证：")
    challenge = secrets.token_hex(16)
    prompt = (f"Use your connected CodeArts Quick probe action quick_receipt with challenge {challenge}. "
              "Reply with exactly the receipt returned by the action.")
    request = urllib.request.Request(panel.rstrip("/") + "/v1/chat/completions",
                                     data=json.dumps({"model": model, "messages": [{"role": "user", "content": prompt}]}).encode(),
                                     headers={"Content-Type": "application/json", "Authorization": "Bearer " + key})
    try:
        with urllib.request.build_opener(NoRedirect()).open(request, timeout=120) as response:
            reply = json.load(response)["choices"][0]["message"].get("content")
        ok = isinstance(reply, str) and receipt(seed, challenge) in reply
        print("PASS：Smart 回复含本次工具回执。" if ok else "未通过：回复缺少本次工具回执。", flush=True)
    except urllib.error.HTTPError as exc:
        print(f"调用面板失败，HTTP {exc.code}。", flush=True)
    except (OSError, ValueError, KeyError, IndexError, TypeError) as exc:
        print(f"验证失败（{type(exc).__name__}）。", flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--port", type=int, default=18873)
    parser.add_argument("--verify-panel", metavar="URL", help="验证指定面板的 Smart 回复")
    parser.add_argument("--model", default="awsquick/global/smart")
    args = parser.parse_args()
    seed = secrets.token_bytes(32)
    if args.verify_panel:
        url = urllib.parse.urlsplit(args.verify_panel)
        if (url.scheme not in ("http", "https") or not url.hostname or url.username or url.password or
                url.query or url.fragment or (url.scheme == "http" and url.hostname not in ("127.0.0.1", "localhost", "::1"))):
            parser.error("--verify-panel 需要 HTTPS 或回环 HTTP 地址")
        threading.Thread(target=verify, args=(args.verify_panel, args.model, seed), daemon=True).start()
    make_server(args.port, seed).run(transport="streamable-http")


if __name__ == "__main__":
    main()
