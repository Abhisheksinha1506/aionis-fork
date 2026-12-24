#!/usr/bin/env python3
"""Register the demo user and agents. Safe to run more than once."""

import sys

import aionis_admin
from config.api_config import api_config

AGENTS = [
    ("contract-parser", "Contract Parser", "crud", False),
    ("risk-assessor", "Risk Assessor", "crud", False),
    ("portfolio-analyzer", "Portfolio Analyzer", "crud", False),
    ("market-data-external", "External Market Data Provider", "r", True),
]


def main() -> int:
    if not api_config.aionis_api_key:
        print("❌ AIONIS_API_KEY is not set. See the Quick Start in README.md.")
        return 1

    print("Registering agents...")
    try:
        aionis_admin.register_user(aionis_admin.DEMO_USER)
        for agent_id, name, permission, guest in AGENTS:
            aionis_admin.register_agent(agent_id, name, permission, guest)
        aionis_admin.allow_agents([agent[0] for agent in AGENTS])
    except Exception as e:
        print(f"❌ Registration failed: {e}")
        return 1

    print("Registration complete!")
    return 0


if __name__ == "__main__":
    sys.exit(main())
