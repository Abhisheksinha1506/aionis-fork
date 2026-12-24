"""E2E check: the demo scripts run against a live server, and the demo agents share findings through it.

A local stand-in answers the Claude API calls, so the check needs no Claude credentials and costs nothing.
"""

import json
import os
import subprocess
import sys
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

import requests

BASE_URL = os.getenv("AIONIS_BASE_URL", "http://127.0.0.1:8080")
MODEL = "claude-opus-5-6"
FINDING = "Liability is capped at 4711 euros"
RATING = "Overall risk rating is 7 of 10"

# (text that identifies the prompt, text that must have reached it through Aionis, answer)
ANSWERS = [
    ("Answer: YES or NO", "", "Yes."),
    ("Analyze this legal contract", "", f"Contract analysis. {FINDING}. Compliance is not covered."),
    ("CONTRACT ANALYSIS FROM PREVIOUS AGENT", FINDING, f"Risk assessment. {RATING}."),
    ("CONTEXT FROM AIONIS SESSION", RATING, "Final contract report."),
    ("Analyze this investment portfolio", "", "Portfolio analysis. Current market data is needed."),
    ("REAL-TIME MARKET DATA", "AAPL", "Final portfolio report."),
]
seen = []
problems = []


class FakeClaude(BaseHTTPRequestHandler):
    def do_GET(self):
        self.reply(200, {"type": "model", "id": MODEL, "display_name": MODEL, "created_at": "2026-01-01T00:00:00Z"})

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        prompt = body["messages"][0]["content"]
        marker, needed, answer = next((a for a in ANSWERS if a[0] in prompt), (None, "", ""))
        if marker is None or body["model"] != MODEL or needed not in prompt:
            problems.append(f"unexpected request, wanted {needed!r}: {prompt[:300]}")
            self.reply(400, {"type": "error", "error": {"type": "invalid_request_error", "message": "unexpected"}})
            return
        seen.append(marker)
        self.reply(200, {
            "id": "msg_ci", "type": "message", "role": "assistant", "model": MODEL,
            "stop_reason": "end_turn", "stop_sequence": None, "usage": {"input_tokens": 1, "output_tokens": 1},
            # Current models return a thinking block before the text.
            "content": [{"type": "thinking", "thinking": "", "signature": "ci"}, {"type": "text", "text": answer}],
        })

    def reply(self, status, payload):
        data = json.dumps(payload).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def log_message(self, *args):
        pass


def run(script, stdin="", expected=0, **env):
    # Run inside demo/, as its README says.
    result = subprocess.run([sys.executable, script], cwd="demo", input=stdin, capture_output=True, text=True,
                            timeout=120, env={**demo_env, **env})
    output = result.stdout + result.stderr
    assert result.returncode == expected, f"{script} exited {result.returncode}:\n{output}"
    return output


signup = requests.post(f"{BASE_URL}/control/v1/signup", json={"name": "Demo"}, timeout=30)
signup.raise_for_status()
key = signup.json()["api_key"]
fake = ThreadingHTTPServer(("127.0.0.1", 0), FakeClaude)
threading.Thread(target=fake.serve_forever, daemon=True).start()
demo_env = {**os.environ, "AIONIS_BASE_URL": BASE_URL, "AIONIS_API_KEY": key, "DEMO_CLAUDE_MODEL": MODEL,
            "ANTHROPIC_API_KEY": "ci", "ANTHROPIC_BASE_URL": f"http://127.0.0.1:{fake.server_port}",
            "PYTHON_DOTENV_DISABLED": "1", "PYTHONIOENCODING": "utf-8"}

assert "AIONIS_API_KEY is not set" in run("run_demo.py", expected=1, AIONIS_API_KEY="")
assert "Missing agents" in run("run_demo.py", expected=1)

# An agent that is already in the group must stay in it.
headers = {"Authorization": f"Bearer {key}"}
group = f"{BASE_URL}/cluster/v1/agent-groups/default"
requests.post(f"{BASE_URL}/cluster/v1/agents/", headers=headers, timeout=30,
              json={"agent_id": "other", "name": "Other", "permission": "r"}).raise_for_status()
requests.put(group, headers=headers, json={"variable": "agent_ids", "value": ["other"]}, timeout=30).raise_for_status()
for _ in range(2):
    assert "Registration complete!" in run("simple_demo.py")
members = requests.get(group, headers=headers, timeout=30).json()["agent_ids"]
assert sorted(members) == ["contract-parser", "market-data-external", "other", "portfolio-analyzer", "risk-assessor"]

output = run("run_demo.py", "1\nReview this supplier contract\nquit\n2\nAnalyze my portfolio\nquit\n3\n")
assert not problems, "\n".join(problems) + output
assert "Final contract report." in output, output
assert "Final portfolio report." in output, output
assert "Status: 200" in output and "Retrieved 0 messages" not in output, output
for failure in ("AIONIS ERROR", "ERROR\033", "Error processing", "decision failed", "Traceback"):
    assert failure not in output, output
assert set(seen) >= {marker for marker, _, _ in ANSWERS[1:]}, seen

# Ending the input must end the demo.
run("run_demo.py", "1\n")
print("Demo E2E checks passed")
