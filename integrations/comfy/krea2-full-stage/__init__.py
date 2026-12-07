"""CPU staging validation only; never install this endpoint in production."""
from aiohttp import web
import execution
from server import PromptServer


@PromptServer.instance.routes.post("/gateway-krea-stage/validate")
async def validate(request):
    body = await request.json()
    prompt = body.get("prompt")
    if not isinstance(prompt, dict) or not 0 < len(prompt) <= 500:
        return web.json_response({"error": "invalid_graph"}, status=400)
    result = await execution.validate_prompt("cpu-krea-stage-validation", prompt, ["4071"])
    return web.json_response({"valid": result[0], "error": result[1],
                              "outputs": result[2], "node_errors": result[3],
                              "queued": False})


NODE_CLASS_MAPPINGS = {}
