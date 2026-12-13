import unittest
from types import SimpleNamespace

from aiohttp import web
from aiohttp.test_utils import TestClient, TestServer

from generation_progress import GenerationProgress, TOKEN_HEADER, install_generation_progress


class ProgressTimingTests(unittest.TestCase):
    def setUp(self):
        self.now = 100
        self.tracker = GenerationProgress(lambda: self.now)
        self.event("execution_start")
        self.event("executing", node="worker:14", display_node="14")

    def event(self, kind, prompt_id="run-a", **data):
        self.tracker.observe(kind, dict(prompt_id=prompt_id, **data))

    def step(self, at, value, total=25, **kwargs):
        self.now = at
        self.event("progress", node="worker:14", value=value, max=total, **kwargs)

    def snapshot(self, prompt_id="run-a"):
        return self.tracker.snapshot(prompt_id)

    def test_estimates_from_actual_step_intervals_without_a_client(self):
        self.step(130, 1)
        self.assertEqual(self.snapshot(), dict(prompt_id="run-a", node="14", step=1, total=25))
        self.step(147.82, 2)
        sample = self.snapshot()
        self.assertEqual(sample["milliseconds_per_step"], 17820)
        self.assertAlmostEqual(sample["remaining_milliseconds"], 409860, delta=1)
        self.now += 5
        self.assertEqual(self.snapshot()["remaining_milliseconds"], sample["remaining_milliseconds"] - 5000)
        self.now += 70
        self.assertEqual(self.snapshot()["milliseconds_per_step"], 17820)
        self.assertNotIn("remaining_milliseconds", self.snapshot())

    def test_counter_changes_and_new_stages_do_not_keep_the_previous_rate(self):
        self.step(105, 2, 4)
        self.step(109, 4, 4)
        self.assertEqual(self.snapshot()["milliseconds_per_step"], 2000)
        self.assertNotIn("remaining_milliseconds", self.snapshot())
        self.step(110, 4, 4)
        self.assertEqual(self.snapshot()["milliseconds_per_step"], 2000)
        self.step(112, 1, 4)
        self.assertNotIn("milliseconds_per_step", self.snapshot())
        self.step(114, 2, 3)
        self.assertNotIn("milliseconds_per_step", self.snapshot())
        self.event("executing", node="15")
        self.step(116, 3, 3)
        self.assertEqual(self.snapshot(), dict(prompt_id="run-a", node="15", step=0, total=0))

    def test_other_prompts_invalid_updates_and_completion(self):
        self.step(101, 1)
        self.step(105, 2, prompt_id="run-b")
        self.step(106, 2.5)
        self.step(108, 99)
        self.assertEqual(self.snapshot()["step"], 1)
        self.assertIsNone(self.snapshot("run-b"))
        self.event("execution_interrupted")
        self.assertIsNone(self.snapshot())
        self.step(111, 2)
        self.assertIsNone(self.snapshot())
        self.event("execution_start", "run-b")
        self.event("executing", "run-b", node="20")
        self.assertIsNone(self.snapshot())
        self.assertEqual(self.snapshot("run-b")["node"], "20")


class ProgressEndpointTests(unittest.IsolatedAsyncioTestCase):
    async def test_optional_observer_keeps_events_and_requires_internal_key(self):
        events = []
        server = SimpleNamespace(routes=web.RouteTableDef(), send_sync=lambda *args: events.append(args))
        headers = {TOKEN_HEADER: "k" * 64}
        install_generation_progress(server, headers[TOKEN_HEADER])
        app = web.Application()
        app.add_routes(server.routes)
        route = "/ai-gateway/generation/progress?prompt_id=active-task"
        async with TestClient(TestServer(app)) as client:
            self.assertEqual((await client.get(route)).status, 404)
            self.assertEqual(await (await client.get(route, headers=headers)).json(), None)
            for event, data in [
                ("execution_start", {"prompt_id": "active-task"}),
                ("executing", {"prompt_id": "active-task", "node": "14"}),
                ("progress", {"prompt_id": "active-task", "node": "14", "value": 2, "max": 25}),
                (1, b"preview"),
            ]:
                server.send_sync(event, data, "original-client")
                self.assertEqual(events[-1], (event, data, "original-client"))
            result = await client.get(route, headers=headers)
            self.assertEqual(result.headers["Cache-Control"], "no-store")
            self.assertEqual(await result.json(), dict(prompt_id="active-task", node="14", step=2, total=25))
            second = await client.get(route, headers=headers)
            self.assertEqual(await second.json(), await result.json())
            self.assertEqual((await client.get(route + "&prompt_id=other", headers=headers)).status, 400)
            server.send_sync("execution_success", {"prompt_id": "active-task"})
            self.assertIsNone(await (await client.get(route, headers=headers)).json())


if __name__ == "__main__":
    unittest.main()
