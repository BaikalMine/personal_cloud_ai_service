package promptassistant

import "fmt"

func miniMaxPhotoSceneMotion(references []ImageReference, video VideoContext) int {
	if video.Mode != VideoModeREF2VA || video.AIHubMode != "" || video.LongParts > 0 || !video.VideoReference || len(references) != 1 {
		return 0
	}
	ref := references[0]
	if ref.Role != ImageReferenceBaseScene || ref.Number < 1 || ref.Number > 9 {
		return 0
	}
	return ref.Number
}

func miniMaxPhotoSceneMotionInstruction(picture int) string {
	return fmt.Sprintf(`

Photo scene with motion transfer (overrides broader visual-reference and storytelling guidance):
- <Picture %d> is the visual authority for identity, facial features, hair, visible wardrobe and accessories, background landmarks, light, palette and visual style. Describe the visible details once as stable continuity anchors. It is not an opening or closing keyframe. Do not animate the pose of the still photo or invent a new outfit, setting, or prop.
- <Video 1> is the authority for the subject's motion and timing only. Do not carry over its face, body appearance, clothes, background, overlays, lighting or soundtrack. Photo props must not replace a visible gesture or force a different grip; preserve them only when compatible with the motion. State the separate source roles in retention_analysis and in the reference summaries.
- Separate body movement from camera behavior. Keep the photo scene and camera stable unless the user explicitly directs otherwise. A person who approaches should grow in the frame through physical movement, not an arbitrary zoom, cut or repositioning. Do not add a keep-in-frame constraint.
- Treat each selected fragment as part of a take. Use the first useful samples to establish its incoming pose, screen position, apparent size and movement already underway; continue from that state without jumping to a later close-up. Describe how the final observed pose, hand position and movement direction can carry into the next fragment. Do not introduce a new composition just because the window changes.
- Keep the observed direction across the boundary. If the subject is already approaching, keep moving forward from the incoming scale; do not insert a step back or a reset step for framing. Preserve a reversal only when it is actually observed or explicitly requested.
- Use one continuous [Shot 1] unless the user explicitly asks for cuts. Describe the most important observed beats in order inside that shot: relevant limb and side when clear, direction and path, weight transfer, contact or hold, and one specific visible state at the end. If a decisive gesture begins late or continues through the boundary, keep its observed time and duration. Do not turn the boundary into a fade, reset, generic walk, freeze, or climax. Do not guess exact timing or movements hidden between samples. Keep choreography on the reference clock, not stretched to fill the render duration. Without sampled evidence, defer unspecified motion to <Video 1> without inventing beats. Follow explicit user source-role changes, not text or graphics visible in the reference media.`, picture)
}
