"""E2E check: only paid subscriptions change the plan, and usage counts every stored message."""

import hashlib
import hmac
import json
import os
import time

import httpx

client = httpx.Client(base_url=os.getenv("AIONIS_BASE_URL", "http://127.0.0.1:8080"), timeout=30)


def call(method, path, expected=200, **kwargs):
    resp = client.request(method, path, **kwargs)
    assert resp.status_code == expected, f"{method} {path}: {resp.status_code} {resp.text}"
    return resp.json()


account = call("POST", "/control/v1/signup", 201, json={"name": "Billing"})
client.headers["Authorization"] = f"Bearer {account['api_key']}"
org_id = account["organization"]["id"]


def stripe(event_id, event_type, **fields):
    """Send a signed Stripe event for this organization."""
    metadata = {"org_id": org_id, "plan_tier": "pro"}
    event = {"id": f"{event_id}_{org_id}", "type": event_type, "data": {"object": {"metadata": metadata, **fields}}}
    payload = json.dumps(event).encode()
    now = str(int(time.time()))
    secret = os.environ["AIONIS_STRIPE_WEBHOOK_SECRET"].encode()
    signature = hmac.new(secret, f"{now}.".encode() + payload, hashlib.sha256).hexdigest()
    return call("POST", "/billing/v1/webhooks/stripe", content=payload,
                headers={"Stripe-Signature": f"t={now},v1={signature}"})


def assert_billing(plan, status):
    billing = call("GET", "/control/v1/billing")
    assert (billing["plan_tier"], billing["billing_status"]) == (plan, status), billing
    return billing


checkout = {"id": "cs_1", "customer": "cus_1", "subscription": "sub_1", "status": "complete", "payment_status": "paid"}
stripe("evt_checkout", "checkout.session.completed", **checkout)
assert assert_billing("pro", "active")["billing_subscription_id"] == "sub_1"

assert stripe("evt_customer", "customer.updated", id="cus_1")["ignored"]
assert_billing("pro", "active")

stripe("evt_deleted", "customer.subscription.deleted", id="sub_1", customer="cus_1", status="canceled")
assert_billing("free", "canceled")

# A late checkout event must not bring the ended subscription back. A new subscription still upgrades.
stripe("evt_late_checkout", "checkout.session.completed", **checkout)
assert_billing("free", "canceled")
stripe("evt_new_checkout", "checkout.session.completed", **{**checkout, "id": "cs_2", "subscription": "sub_2"})
assert_billing("pro", "active")

# The session ID contains a resource name on purpose: it must not change how a write is counted.
call("POST", "/cluster/v1/agents/", 201, json={"agent_id": "bill-agent", "name": "CI", "permission": "crud"})
call("POST", "/cluster/v1/session-types/", 201, json={"session_type_id": "bill-type", "name": "CI"})
call("POST", "/cluster/v1/users/", 201, json={"user_id": "bill-user"})
call("POST", "/cluster/v1/sessions/", 201,
     json={"session_id": "memories", "user_id": "bill-user", "session_type_id": "bill-type"})
messages = {"messages": [{"role": "user", "role_type": "user", "content": text} for text in ("one", "two", "three")]}
for method, path, status in (("POST", "memories", 201), ("POST", "knowledge", 201), ("PUT", "knowledge", 200)):
    call(method, f"/sessions/v1/memories/{path}/", status, json=messages,
         params={"agent_id": "bill-agent", "user_id": "bill-user"})

expected = {"daily_messages": 9, "daily_episodes": 3, "total_messages": 3}  # PUT replaced the first six
for _ in range(20):  # The counters are updated in the background.
    usage = call("GET", "/control/v1/usage")["usage"]
    if usage["daily_messages"] >= expected["daily_messages"]:
        break
    time.sleep(0.25)
assert {key: usage[key] for key in expected} == expected, usage
print("Billing and usage E2E checks passed")
