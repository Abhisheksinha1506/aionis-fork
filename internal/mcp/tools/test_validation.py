"""Unit tests for MCP path/identifier validation."""

import importlib.util
import pathlib
import unittest

_VALIDATION_PATH = pathlib.Path(__file__).resolve().parent / "validation.py"
_SPEC = importlib.util.spec_from_file_location("mcp_tools_validation", _VALIDATION_PATH)
_MOD = importlib.util.module_from_spec(_SPEC)
assert _SPEC and _SPEC.loader
_SPEC.loader.exec_module(_MOD)
validate_identifier = _MOD.validate_identifier


class TestIdentifierValidation(unittest.TestCase):
    def test_valid_identifiers(self):
        for val in ("sess-123", "agent_01", "user.name-2", "abc"):
            self.assertEqual(validate_identifier(val, "session_id"), val)

    def test_rejects_path_traversal_and_url_injection(self):
        bad_values = [
            "",
            None,
            "../cluster/v1/users",
            "sess/../admin",
            "sess/sub",
            r"sess\sub",
            "sess?admin=1",
            "sess#frag",
            "sess%2e%2e",
            ".hidden",
            "-leading-dash",
            "a" * 129,
        ]
        for val in bad_values:
            with self.subTest(val=val):
                with self.assertRaises(ValueError):
                    validate_identifier(val, "session_id")


if __name__ == "__main__":
    unittest.main()
