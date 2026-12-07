import unittest
from pathlib import Path

import yaml


class EgressComposeTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        with (Path(__file__).resolve().parents[1] / "egress.compose.yml").open(encoding="utf-8") as source:
            cls.config = yaml.safe_load(source)

    def test_tmpfs_options_form_one_mount(self):
        self.assertEqual(self.config["services"]["harness-egress"]["tmpfs"],
                         ["/tmp:rw,nosuid,nodev,size=32m,mode=1777"])

    def test_proxy_has_no_host_mounts_or_published_ports(self):
        service = self.config["services"]["harness-egress"]
        self.assertNotIn("volumes", service)
        self.assertNotIn("ports", service)
        self.assertTrue(service["read_only"])
        self.assertEqual(service["cap_drop"], ["ALL"])

    def test_harness_does_not_receive_public_network(self):
        harness = self.config["services"]["harness"]
        self.assertNotIn("networks", harness)
        self.assertEqual(self.config["services"]["harness-egress"]["networks"],
                         ["harness-private", "harness-egress-public"])

    def test_proxy_environment_is_compatible_with_windows_json_parser(self):
        env = self.config["services"]["harness"]["environment"]
        self.assertEqual(len(env), len({key.lower() for key in env}))
        self.assertEqual(env["https_proxy"], "http://harness-egress:3128")
        self.assertIn("gateway-harness", env["no_proxy"].split(","))


if __name__ == "__main__":
    unittest.main()
