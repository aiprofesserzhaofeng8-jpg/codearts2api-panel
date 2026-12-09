#!/usr/bin/env python3
"""Measure one local gateway streaming request (Unix, Python standard library).

Set KIRO_PROBE_MODEL and KIRO_PROBE_API_KEY in the environment, then run:
    python3 scripts/kiro-first-byte.py [--count N] [--timeout SECONDS]
Defaults: one request, a separate 300-second total deadline for each request.
Each iteration sends exactly one POST to
http://127.0.0.1:10087/v1/chat/completions, without proxies, redirects or retries.
The gateway itself may apply its configured upstream retry policy.

Each attempted request prints exactly one JSON line containing only:
  headers_ms: elapsed time until the GATEWAY HTTP response headers are parsed;
              this does not measure upstream headers or model computation.
  first_data_ms: elapsed time until a blank line dispatches the first complete
                 SSE event containing data, including empty/role/error/[DONE]
                 data, not necessarily the first generated text token. Comments
                 do not count; null if EOF precedes any complete data event.
  end_ms: elapsed time to a complete SSE [DONE] event, or normal HTTP body EOF
          if there is no [DONE]. A finish_reason alone does not end the reading,
          so trailing usage events can arrive. Timeout/read failure leaves null.
  http_status: the gateway's status code, or null before headers are parsed.
Times use a monotonic clock starting immediately before connecting; unreached
stages are null. SSE supports multiline data, comments, UTF-8 BOM, CR/LF/CRLF
and arbitrary transport splits. An unfinished event at EOF is discarded.

The absolute SIGALRM deadline covers connect, request write, header parsing and
body reading, including slow trickles within http.client's internal reads.
Socket timeouts additionally use the remaining budget, never a fresh deadline.
Only headers and events are inspected in memory; no body, header, credential or
exception text is printed or saved. Exit: 0 for all successful measurements;
1 if any request fails (including non-2xx, non-SSE, missing data or SSE error);
2 for invalid input/unsupported platform; 130 for interruption. Normal EOF is
a measurement endpoint, not proof that the model completed its answer.
"""

import argparse
import codecs
import http.client
import json
import math
import os
import signal
import sys
import time


PROMPT = (
    "Solve this mathematical problem with a detailed, self-contained derivation: "
    "Let a(n) count the permutations of 1,...,n with no fixed points and no "
    "cycles of length two. Derive its exponential generating function, obtain "
    "an exact coefficient formula and a recurrence with initial conditions, "
    "compute a(n) for n=0 through 12, and prove the limiting ratio a(n)/n!. "
    "Then derive an explicit finite-n bound on the error in that limit and "
    "verify the first six cases independently. Explain each mathematical step "
    "and check that the formula, recurrence and numerical table agree."
)


class SafeParser(argparse.ArgumentParser):
    def error(self, message):
        # argparse's original message may contain arbitrary user-supplied text.
        self.exit(2, "Invalid arguments; use --count POSITIVE_INTEGER and "
                  "--timeout POSITIVE_SECONDS.\n")


def positive_count(value):
    if not value.isascii() or not value.isdecimal() or int(value) < 1:
        raise argparse.ArgumentTypeError("count must be positive")
    return int(value)


def positive_timeout(value):
    number = float(value)
    if not math.isfinite(number) or number <= 0:
        raise argparse.ArgumentTypeError("timeout must be finite and positive")
    return number


class Deadline:
    def __init__(self, expires):
        self.expires = expires

    def remaining(self):
        remaining = self.expires - time.monotonic()
        if remaining <= 0:
            raise TimeoutError
        return remaining

    @staticmethod
    def expire(signum, frame):
        raise TimeoutError

    def __enter__(self):
        self.previous = signal.signal(signal.SIGALRM, self.expire)
        try:
            signal.setitimer(signal.ITIMER_REAL, self.remaining())
        except BaseException:
            signal.signal(signal.SIGALRM, self.previous)
            raise
        return self

    def __exit__(self, exc_type, exc_value, traceback):
        signal.setitimer(signal.ITIMER_REAL, 0)
        signal.signal(signal.SIGALRM, self.previous)


class SSE:
    def __init__(self, on_data):
        self.on_data = on_data
        self.decoder = codecs.getincrementaldecoder("utf-8-sig")(errors="replace")
        self.line = []
        self.after_cr = False
        self.data = []
        self.event = ""
        self.done = False
        self.failed = False

    def feed(self, chunk):
        for char in self.decoder.decode(chunk):
            if self.after_cr:
                self.after_cr = False
                if char == "\n":
                    continue
            if char in "\r\n":
                self.process_line("".join(self.line))
                self.line.clear()
                self.after_cr = char == "\r"
                if self.done:
                    return
            else:
                self.line.append(char)

    def process_line(self, line):
        if not line:
            if self.event == "error":
                self.failed = True
            if self.data:
                self.on_data()
                payload = "\n".join(self.data)
                if payload.strip() == "[DONE]":
                    self.done = True
                elif payload:
                    try:
                        value = json.loads(payload)
                    except ValueError:
                        self.failed = True
                    else:
                        if (not isinstance(value, dict) or "error" in value
                                or value.get("type") == "error"):
                            self.failed = True
            self.data.clear()
            self.event = ""
            return
        if line.startswith(":"):
            return
        field, _, value = line.partition(":")
        if value.startswith(" "):
            value = value[1:]
        if field == "data":
            self.data.append(value)
        elif field == "event":
            self.event = value


def measure(body, api_key, timeout):
    result = dict(headers_ms=None, first_data_ms=None, end_ms=None,
                  http_status=None)
    connection = None
    response = None
    started = time.monotonic()

    def elapsed():
        return round((time.monotonic() - started) * 1000, 3)

    def first_data():
        if result["first_data_ms"] is None:
            result["first_data_ms"] = elapsed()

    exit_code = 1
    try:
        with Deadline(started + timeout) as deadline:
            connection = http.client.HTTPConnection(
                "127.0.0.1", 10087, timeout=deadline.remaining())
            connection.connect()
            sock = connection.sock
            sock.settimeout(deadline.remaining())
            connection.request(
                "POST", "/v1/chat/completions", body=body,
                headers={"Authorization": "Bearer " + api_key,
                         "Content-Type": "application/json",
                         "Accept": "text/event-stream",
                         "Accept-Encoding": "identity"})
            sock.settimeout(deadline.remaining())
            response = connection.getresponse()
            deadline.remaining()
            result["headers_ms"] = elapsed()
            result["http_status"] = response.status
            is_sse = response.getheader("Content-Type", "").split(";", 1)[0]
            is_sse = is_sse.strip().lower() == "text/event-stream"
            parser = SSE(first_data)
            while True:
                # Keep this socket reference: getresponse() can detach it from
                # the connection for a response with Connection: close.
                sock.settimeout(deadline.remaining())
                chunk = response.read1(4096)
                deadline.remaining()
                if not chunk:
                    # read1() may report premature EOF for a Content-Length
                    # body without raising IncompleteRead itself.
                    if response.length not in (None, 0):
                        raise http.client.IncompleteRead(b"")
                    result["end_ms"] = elapsed()
                    break
                if is_sse:
                    parser.feed(chunk)
                    if parser.done:
                        result["end_ms"] = elapsed()
                        break
                if response.length == 0:
                    result["end_ms"] = elapsed()
                    break
            if (200 <= response.status < 300 and is_sse
                    and result["first_data_ms"] is not None
                    and not parser.failed):
                exit_code = 0
    except KeyboardInterrupt:
        exit_code = 130
    except Exception:
        # Never expose exception text: it can contain headers or body fragments.
        exit_code = 1
    finally:
        for resource in (response, connection):
            if resource is not None:
                try:
                    resource.close()
                except Exception:
                    exit_code = 1
    return result, exit_code


def main():
    parser = SafeParser(prog="kiro-first-byte.py", description=__doc__)
    parser.add_argument("--count", type=positive_count, default=1)
    parser.add_argument("--timeout", type=positive_timeout, default=300.0)
    args = parser.parse_args()
    model = os.environ.get("KIRO_PROBE_MODEL", "")
    api_key = os.environ.get("KIRO_PROBE_API_KEY", "")
    if not model.strip() or not api_key or any(
            ord(char) < 33 or ord(char) > 126 for char in api_key):
        print("Set KIRO_PROBE_MODEL and a valid KIRO_PROBE_API_KEY in the "
              "environment.", file=sys.stderr)
        return 2
    if not hasattr(signal, "setitimer") or not hasattr(signal, "SIGALRM"):
        print("This probe requires Unix interval timers.", file=sys.stderr)
        return 2
    body = json.dumps({"model": model, "stream": True,
                       "messages": [{"role": "user", "content": PROMPT}]
                       }).encode("utf-8")
    exit_code = 0
    for _ in range(args.count):
        result, status = measure(body, api_key, args.timeout)
        print(json.dumps(result, separators=(",", ":")), flush=True)
        if status == 130:
            return status
        if status:
            exit_code = status
    return exit_code


if __name__ == "__main__":
    try:
        sys.exit(main())
    except KeyboardInterrupt:
        sys.exit(130)
    except Exception:
        # Also suppress traceback disclosure for setup/output failures.
        sys.exit(1)
