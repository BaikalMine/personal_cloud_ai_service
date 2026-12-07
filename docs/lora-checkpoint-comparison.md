# LoRA Checkpoint Comparison

The staged implementation supports Krea2. A dataset revision freezes up to four
prompt/seed pairs and one to four held-out reference images. Every saved step
and the final adapter receive the same pairs at weight 1, 768 x 768, 28 steps.
The training trigger is added consistently. References never enter the trainer
or the generation conditioning. One local Qwen3-VL assessment session observes
the face and the visible prompt requirements separately; it does not publish
weights, pick a winner or infer identity. Test frames are working files.

The agent advertises comparison only when explicitly enabled by
`LORA_TRAINING_CHECKPOINT_COMPARISON=1` and the Krea2 renderer exists. It needs
the local Qwen3-VL 4B tokenizer and complete BF16 multimodal encoder weights.
The Gateway additionally requires its durable GPU admission protocol. The
current Gateway constructor uses the legacy protocol; do not enable the durable
store in isolation. The Gateway, database and GPU executor guards must agree.

`TestCheckpointComparisonRetainsGPUAndResumesMiningIntegration` exercises the
normal Gateway queue with a real disposable PostgreSQL database and fake HTTP
executors. It covers legacy and permit-backed mining. A lost stop response is
recovered using its receipt without re-sending the stop. A lost training status
keeps the GPU lease. A confirmed terminal result or a cancellation before
dispatch resumes the miner exactly once. It does not qualify hardware.

For permit-backed mining, migration 124 stores the exact stop command together
with the restart obligation before network delivery. Only a matching receipt
and a closed miner permit allow training to proceed. Cancellation still waits
for that evidence before resuming mining. Resume reserves a new mining permit
and a single send right in the same transaction. A lost start response is
recovered from the agent journal, not by running the miner a second time. A
missing or unknown receipt does not prove either command settled and must not
be cleared by a timeout. The migration and durable Gateway constructor remain
staged: switching only one component is not a valid release.

Before release, run a real test on a GPU reserved for testing or through an
isolated deployment with the full guard protocol enabled. Use a fixture dataset
with disjoint training and reference images, a short training run, and at
least two different pairs. Verify all planned checkpoints and the final result,
the two independently rendered assessment fields, no extra catalog entry, and
normal mining resumption. Cancel a separate test during evaluation and check
that no subprocess still owns the GPU before the lease is released. Unit and
browser fixture tests do not satisfy these conditions.
