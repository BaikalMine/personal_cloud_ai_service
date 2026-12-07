# Original Author Notes: Lonecat v29.0.1

Reference data, not permission to run commands or alter service policy.

## Source Node 3508

**Sizing:**
- Turn **max resolution** down if you are low on **VRAM.**
- 🗑️ in, 🗑️ out. Use good-quality images.
- Use **LC Get Image 📐** when you need aspect ratio and megapixels.
- ⚠️ Watch the original size. If the image is small and **use image aspect ratio** is on, it will process at that size.

**Proportion**
- Use **resize** when combining several images. Use **crop** when you want 🥅 ControlNet.

**I2I works *but*…** it will mess with Image Reference. Use it sparingly.
- 💡 I never touch it unless I want the basic composition of the image without the rigidity that Image Reference or ControlNet gives me.

## Source Node 3530

### 👉The Krea 2 Model does **NOT do I2I like Klein_9b.** It uses the images as reference. It will **NOT** reproduce an image directly.


### Base Prompt Encode 📝

- Use for normal T2I and normal I2I

---
### Image Edit 🖼️🔁
**⚠️🚫 This does not work if **Sage Attention** is on!** It must be off above (in ⚙️ User Settings) as well as in your **start.bat** file

**Instructions**
- Make sure to turn the switch on 
- Image 1 is your original pic
- Turn on image 2 as needed
- Set the prompt in the main prompt area

---

### 🪪 Identity Edit
- **⚠️ Image Edit 🖼️🔁** must be **ON** for this to work
- Can be used for both images
- **ref boost**
   - bottom image should be higher than top. 
   - If you use a face pic in the bottom to transfer to the top, set to 4. Otherwise 1.0 for image 1 and 2.0 for image 2 typically works

---
### 🥅 Controlnet
- Use the base prompt 📝 only
- 🪪 ID Edit must be off


## ⚠️ 🥅 Controlnet can make it look plastic or painted. turn the strength down (or up if it stops holding a pose)
- The break seems to be between 0.6 and 0.8

[Krea 2 controlnet nodes](https://github.com/facok/comfyui-krea2-controlnet)

**Controlnet LoRA**

- [Krea 2 depth controlnet LoRA](https://huggingface.co/Patil/Krea-2-depth-controlnet/resolve/main/depth-control-lora.safetensors?download=true)
- I am assuming that as this model advances, there will be more as of July 7th, 2026, only Depth is available.


**⚙️ settings**

## ⚠️ **Base prompt encode📝**  needs to be used 

- **AIO Preprocessor**: again, I assume this model will get more options. Right now leave it at **depth**

- **LoRA strength** seems to work best at 1.0

**Krea2 Control Image Encode:**
- I have it set for "Match Image Latent", which automatically resizes it per the workflow size. 
- Crop and other settings are not needed unless you override the latent. 

## Source Node 3502

## LC Vision Caption 📝

**LC Vision Loader 🔬**:
- ⚠️ This auto downloads the model you choose on the first run, so it will take several minutes.
- The model selector shows your already downloaded options as well as available downloads.

**LC Vision Caption 📝**:
- 💡 The node analyzes the image and detects subject, pose, clothing, setting, lighting, color, composition, and mood, not just a one-line summary.
- Each reference gets its own label (`<Reference 1>`, `<Reference 2>`, `<Reference 3>`), described individually instead of mashed into one blob. 😎
- `style_tag` pushes the description toward a specific visual style regardless of what the reference actually looks like.

**💡 Analyzing 3 images at once**
- Custom prompt: "Analyze <Reference 1>, <Reference 2>, and <Reference 3> individually: describe each one's subject, setting, lighting, and mood. Then compare all three and note the key similarities and differences between them."
- The model addresses each picture by its own label instead of blending them together.

## Source Node 3777

# LC123 Settings ⚙️

**Where are they?** Open **Settings** (the gear), then **LC123 Settings ⚙️**. There are five sections: **Align**, **Connections**, **Notes**, **Optimization** and **Performance**.

- 💡 Missing a setting? Restart ComfyUI, then press **Ctrl+F5** so the browser loads the new files.

---

### 📐 Align

**Align tool**
- Default: **On**
- The switch for the whole tool. Off = no **Align** button (the LC logo) in the top toolbar and none of the features below.
- With it on, the **Align** button turns Align on or off **for the open workflow**: light gray with the red flame = on, dark gray with a gray flame = off.
    - That on/off is saved in the workflow. Save it with Align on and it opens with Align on, even on a fresh ComfyUI.
    - Every workflow tab keeps its own. Switch tabs and the tool follows that tab (on in one, off in the other, no mix-ups).
    - Turning it on or off counts as a change to the workflow, so you get the unsaved dot.
- Nodes snap to **Node lines**, groups snap to **Group lines**. A line lights up when you get close.
- Works on the classic canvas and in **Nodes 2.0**.
- **Snap distance** is ComfyUI's own **Snap to grid size** (Settings > Lite Graph > Canvas). Smaller grid = tighter snap. New lines land on that grid too.
    - **Shift** while dragging hands the drag to ComfyUI's own grid snap (no line snap). With **Always snap to grid** on, a line snap still wins on the axis it caught.

**Rulers**
- Default: **On**
- Rulers on the top and left edge while Align is on:
    - **Left click** a ruler: adds a **Node line** (blue). Nodes snap to it.
    - **Right click** a ruler: adds a **Group line** (orange). Groups snap to it.
    - Click a line's marker again to remove it. Drag a marker to move it.
- Lines save with the workflow.

**Line reveal distance (px)**
- Default: **120**
- Lines stay invisible until the cursor or whatever you drag gets this close.

**Also snap to other nodes and groups**
- Default: **Off**
- On = also snap to other nodes' edges and centers (no line is shown for those).

---

### 🔌 Connections

**Connection FX**
- Default: **Off**
- While you drag a wire, every socket it can plug into glows in its socket color.
- Get close and rings pulse out of the socket. Closer = bigger and brighter.
- **Connection FX reach (px):** how close the cursor has to be before the rings start. Default 160.
- **Connection FX zoomed-out glow (%):** zoomed out, every valid socket glows brighter so you can find it. Default 60.
- Classic canvas only. With **Nodes 2.0** on it stays out of the way.

---



---

### 🩺 Optimization

**Optimization report**
- One button. It pans the canvas by itself for a few seconds, times what every pack in the open workflow draws and runs, and scans their files.
- You get a list of what slows your canvas down, biggest first, sorted into:
    - **That pack's own settings** (the exact setting name, where it lives and its current value)
    - **LC123 optimization settings**
    - **ComfyUI settings**
    - **Sidebar tabs**
    - **Required to function** (no setting, it is how that pack works)
- Only node packs used in the open workflow are analyzed.
- Every setting it suggests is checked against its current value:
    - ⚠️ big gain · ✅ worthwhile gain · 💡 small gain
    - ⚪ already set · ➖ does not apply · ℹ️ required, no setting for it
- **Show last run:** the button at the top flips to the previous report. Each new run also shows what got faster and which fixes are done since last time.
    - Only the last run is kept (it survives a refresh). Each run replaces it.
- Nothing is changed. (Keep the mouse still while it runs.)
- 💡 Also in the right-click menu on the empty canvas.

---

### ⚡ Performance

These only change what you see on the canvas. Generation, VRAM, **Save Image** and every **IMAGE** output stay full resolution. (A lighter preview never means a lighter image.)

| Setting | Default | What it does |
|---|---|---|
| **Remove wipe** | Off | Turns off the hover A/B wipe on LC image FX nodes. The last result still shows. |
| **Half-resolution previews** | Off | Draws FX previews at half size. Less work while panning. |
| **Clamp longest side** | Off | Shrinks on-node previews so the longest side fits **Max edge**. |
| **Max edge (px)** | 768 | Only used when **Clamp longest side** is on. Range 256 to 2048. Try 512 on heavy graphs. |
| **No preview when collapsed** | On | Collapsed FX nodes skip drawing their preview. |
| **Hide FX on-node previews** | Off | Hides every LC image FX preview. |
| **Recent colors** | On | Keeps your last 8 custom colors in the right-click **Colors** menu. Adds a Custom picker if Custom Scripts is not installed. |
| **Skin Beauty full preview override** | On | **LC Skin Beauty** keeps a full-quality preview even with half-res or clamp on, so you can still zoom into skin. Wipe still follows **Remove wipe**. |
| **LoRA loader info button** | On | Shows the ℹ button on each **LC LoRA Loader** row. Trigger words come from the LoRA file itself (no internet). Turn off to declutter. |
| **Preview distance (px)** | 40 | Like node text, an on-node image switches off when you zoom out far enough that it is drawn smaller than this. Smaller previews switch off first. 0 = always draw. |

**Never affected:** **LC Image Compare 🔎**, **LC Image Split 🖼️** and **LC Dynamic Overlay** keep their full preview and wipe no matter what (only **Preview distance** switches them off when zoomed far out).

**Suggested setups**
- **Normal use:** leave everything at default.
- **Laggy graph:** turn on **Half-resolution previews** and **Clamp longest side** (Max edge 512). Keep **No preview when collapsed** on.
- **Lightest canvas:** turn on **Hide FX on-node previews**. Use **Image Compare** or **Image Split** when you need to see a before/after.
- 💡 Changes apply on the next redraw. Pan the canvas a little, no restart needed.

---

"True Nothing is. Permitted Everything is"- Yoda Auditore, Assassin's Wars



## Source Node 3778

# Instructions

---

@[card: Follow me](https://civitai.com/user/lonecatone23)

@[card: Follow me](https://www.instagram.com/synth.studio.models/)

@[card: Get my stuff here](https://github.com/lonecatone23)

@[card: Get my models here](https://huggingface.co/Lonecatone23)

@[card: Buy me a ☕](https://ko-fi.com/lonecatone)

### This is many hours of work. If you enjoy it, please 👍 like, 💬 comment, and feel free to ⚡ tip 😉

---

## General
# 🛑🚫✋ Do not manually bypass anything. There are switches for everything.

### ⚠️ If you get a `NoneType` error, it is the ControlNet switches, no image in I2I or mask, or no sampler turned on.

### 💾 Save info
- NOTHING SAVES UNLESS IT IS TURNED ON.
- 📂 Folder labels are in the **Save Group** if you want to change them.
- **Save Post Process** writes the final image **without** metadata. Use that to enter resources by hand on CivitAI if the checkpoint does not show up.

## Model links

For BF16 and NVFP4 variants, see [Comfy-Org/Krea-2](https://huggingface.co/Comfy-Org/Krea-2)

**diffusion_models**
- [krea2_turbo_fp8_scaled.safetensors](https://huggingface.co/Comfy-Org/Krea-2/resolve/main/diffusion_models/krea2_turbo_fp8_scaled.safetensors)
- [Krea2_turbo_bf16](https://civitai.red/api/download/models/3064584?fileId=2943406)
- [krea2_raw](https://huggingface.co/krea/Krea-2-Raw/resolve/main/raw.safetensors?download=true)
- [Krealism](https://civitai.red/models/2786809/krealism?modelVersionId=3139976)
- [Animosity](https://civitai.red/models/2596298/animosity)
- [GGUF version](https://civitai.red/api/download/models/3069586?fileId=2948449). ⚠️ Do not use the other GGUFs on CivitAI. They are garbage.

**text_encoders**
- [qwen3vl_4b_fp8_scaled.safetensors](https://huggingface.co/Comfy-Org/Krea-2/resolve/main/text_encoders/qwen3vl_4b_fp8_scaled.safetensors)
- NSFW [qwen3vl_4b_Heretic](https://civitai.red/api/download/models/3066989?fileId=2945735)

**vae**
- [qwen_image_vae.safetensors](https://huggingface.co/Comfy-Org/Krea-2/resolve/main/vae/qwen_image_vae.safetensors)
- [Krea2_real_vae](https://civitai.red/api/download/models/3068442?fileId=2947164)

**🖌️Anypaint LoRA**
- [krea2_anypaint LoRA](https://huggingface.co/yijunwang2/krea2-anypaint/resolve/main/krea2_anypaint_rank32.safetensors?download=true)

**🪪 Edit LoRA**

- [krea2_identity_edit_v2](https://huggingface.co/conradlocke/krea2-identity-edit/resolve/main/krea2_identity_edit_v2_r128.safetensors?download=true)
- other versions available [here](https://huggingface.co/conradlocke/krea2-identity-edit/tree/main)

**ControlNet LoRA**
- [Krea 2 depth ControlNet LoRA](https://huggingface.co/Patil/Krea-2-depth-controlnet/resolve/main/depth-control-lora.safetensors?download=true)

**Krea 2 Conditioning Rebalance**
- Removes the safety filter for NSFW [HERE](https://github.com/nova452/ComfyUI-ConditioningKrea2Rebalance)

**LC-123 node repo**
- [https://github.com/lonecatone23/ComfyUI_LC123_nodes](https://github.com/lonecatone23/ComfyUI_LC123_nodes)

### I2I and Florence prompt generator
- ⚠️ I2I and Florence must **both** be on to use I2I.
- **Background removal** helps if you do not want the background in the prompt or in the ControlNet. Read the instructions in that group.
- ⚠️ Turn off **text remove** if you are removing the background but **not** using Florence, or you will get a “text” error.
- ControlNet also uses the **I2I** image, so I2I must be on.

### Prompt enhancer **Qwen 📝🪄**
- Use the **Qwen3-VL-8B-Instruct** version.
- Pruned LLM that rewrites your prompt. Put the instructions in the node.
- Prompt length strongly affects speed. Two instruction templates are in **Notes**.
- 💡 If the model will not load or cannot be found, follow [these instructions](https://github.com/huchukato/ComfyUI-QwenVL-Mod).

### Upscale tips
- Low VRAM: keep aspect ratio small and run **SEEDVR2** on the other side.
- **Prescale:** the Aspect Ratio control grows the generation. The slider is for Hi-Rez Fix.
- **Tiled vs not tiled:** tiling splits the image, much faster, small quality cost. Set tile size as high as VRAM allows.

### Hi-Rez upscale
- Realism: UltraSharp, Nickelback, or ESRGAN.
- Anime: AnimeSharp.
- Low VRAM: use the slider at the bottom. It adds tiles by shrinking tile size. Use it only to stop OOM / brick-ups.
- [Upscale models](https://huggingface.co/uwg/upscaler/tree/main/ESRGAN)
- Noise from bad LoRAs: this denoise model cleans a bit better. [Denoise model](https://github.com/cszn/KAIR/releases/download/v1.0/scunet_color_real_gan.pth)

### File locations

```
📂 ComfyUI/
├── 📂 models/
│   ├── 📂 diffusion_models/
│   │   └── krea2_turbo_fp8_scaled.safetensors
│   ├── 📂 text_encoders/
│   │   └── qwen3vl_4b_fp8_scaled.safetensors
│   ├── 📂 vae/
│   │   └── qwen_image_vae.safetensors
│   ├── 📂 loras/
│   │   └── (all LoRAs)
│   ├── 📂 luts/
│   │   └── (LUT files)
│   ├── 📂 ultralytics/
│   │   └── 📂 segm/
│   │       └── (detection files)
│   └── 📂 upscale_models/
│       └── (ESRGAN, Nickelback, etc.)
```

## Source Node 3779

## 💡Tips & Tricks:

What I do...😼

**📝 Prompting:**
- I typically start with an idea, write it in the prompt box, then run it through the enhancer.
- or... I'll run an image through Florence and get the prompt.
- then I'll cut & paste it back into the prompt box and edit it. 

**Steps:**
- I'll typically run every model at the very top range or a few steps over what is recommended. Too many steps overbake it. For Krea2 Turbo, I use 10-12

**🖼️ to 👠👗style, 🎭mask, 🥅 controlnet**
- quality is everything. 🗑️garbage in, 🗑️ garbage out.
- ⚠️ understand the limits of each models controlnet before getting angry with it. Krea2 is designed in a way that does not play nice with controlnet, and currently we are limited to only one set of weights and one type: depth. **It is hit or miss.** I use it to get close. If I want precision, I'll use Flux.
- 👗👠 Using two styles is cool, but a little difficult to control. I always give you options, but I never use more than one image. 
   - 💡 I purposely made it use Image 2 and 3 so that you can still put an image in the first slot for a prompt.

**Settings** 
- I have a set of schedulers and samplers that I like. I use them over and over again and only change them for different styles:
- **regular:**
   - Res_2m/ Beta57 (or bong tangent)
   - Euler/ Simple
   - dpmpp_2m_sde/ sgm_uniform
- **🤡Sampler selector**
   - fully_implicit/radau_iii-3s (or 4s) + Bong tangent or simple

**Sigmas**
- I literally just built this thing. It was anightmare. I'm still messing with it?
- my best settings? Whatever I shipped it with. I have a lot to mess with here. 
- Please share what you learn. 

**Detailer Daemon**
- This is really set and forget with me. On or off once I have it locked in.  

**Hi Res Fix/ Ultimate Upscaler**
- I never upscale past 2.0
- Skin and detail can be a big help here. 
   - siax_200
   - skin_diff_lite
   - foolhardy
- **Anime:** Anime sharp
- **Graphics:** any superscale. I like Nickelback

**🚫NSFW Detailers**
- short of nipples, I have yet to find a reason to use these on Krea2. 

**Detailers**
- I never combine face with eyes. I'll just use face 9 times out of 10 unless I want something special with the eyes

**Seed VR2**
- This collects dust. I use it for commercial or commission graphics. 
   - That being said, I used it a lot when I had lower VRAM. Mainly because pushing the upscaled version through the detailers was VRAM prohibitive.
- for almost any image in everyday use or on the site. The ultimate upscaler is usually enough.

**🎨 Post processing**
- of the ones on the top line, I really only use Contrast adaptive sharpen every day. The others are for when I am trying to get a certain effect
- **Image filter** is your friend. I always leave it a little low on bright and a little high on saturation
- **Optical Realism 📷, 📷 Lens FX, 🔬 Clarity FX.** These are all for realism. 
   - I vary between them. For example, I use several different model and LoRA combinations. One works better for one set, the other for another. 
   - 💡 Never use optical realism and Lens FX at the same time. They get in a cage match. 
- **LUT** My all time favorite. It really can make an image. I like *Cool_Natural_Breeze* 

## Source Node 3784

**Krea Moodboard**

**[Moodboard Gallery](https://www.krea.ai/app?gallery=moodboards)**
- Browse this to see images and the style that they were made with
- You can also 🔎 from the search bar

Moodboard node [Repo](https://github.com/Andro-Meta/ComfyUI-Krea-Moodboards)

**Search, save favorites, roll the 🎲 to get a random one**
- works in conjunction with everything else on this aircraft carrier of a workflow. 
- 💡 Image edit 🖼️🔁 and style transfer 👠👗 tend to override it, so use base prompt encode 📝
- **strength** set at normal seems to work fine.


## Source Node 3785

## LC Vision Prompt Enhancer 📝

**LC Vision Loader 🔬**:
- ⚠️ This auto downloads the model you choose on the first run, so it will take several minutes.
- The model selector shows your already downloaded options as well as available downloads.
- n_ctx. Lower numbers mean less vram when loading...and less quality.
- batch_max_tokens. Lower this to save on VRAM, but again you mess with quality

**LC Vision Prompt Enhancer 📝**:
- Write your rough `prompt_text`, then pick a preset.
   - **Enhance**: adds detail, keeps your original intent.
   - **Refine**: cleans up wording and structure, adds nothing new.
   - **Creative Rewrite**: reimagines the scene around your subject.
   - **Detailed Visual**: maxes out concrete visual detail for photoreal output.
- Text-only, no image or video input needed. It works straight off the prompt.
- ⚠️ **Custom** preset needs an actual system prompt in `custom_system_prompt`. Leave it blank and it errors.
- 💡 **style_tag** locks the rewrite to a specific visual style on top of whatever the preset already does.

## Source Node 3794


# LC Lighting Control V2 🔦 

---

Relight any image from a **normal map** + **depth map** (optional **subject mask**). Real cast shadows, hard or soft.

✋ **Start here**
- Pick a **preset**, then drag the light on the **stage**. That is 90% of it.
- Change any value and the preset flips to **custom** (nothing is lost, it just gets a new label).
- The old **LC Lighting Control 🔦** is a separate node and still works.

### The stage
- **Drag** = X / Y (where the light is. +X is right, +Y is up)
- **Shift+drag** or **wheel** = Z (0 = side on, 1 = head on)
- White = light 1, red = light 2. Pick a gel color and the handle takes it on.
- The blue arrow shows where the shadow falls.
- 💡 A light near the middle is head-on, so it throws no sideways shadow. Move it out to see one.

### Presets
- **Soft window** (left / right), **Rembrandt**, **Split** (hard side), **Top light**, **Under light**, **Rim / back light**, **Golden hour**, **Campfire**, **Cyberpunk**, **Key + fill**, **Flat front**
- A preset sets everything, fine controls included. Start there, then nudge.

### Each light
- **type**: spot = a beam, sun = even light over the whole frame
- **brightness**: 1.2 to 1.5 is a natural key light
- **spread**: how wide the spot beam is (sun ignores it)
- **warmth**: cool blue to warm orange. Golden hour lives around 0.7
- **color** + **color_amount**: an optional colored gel (red, orange, yellow, green, cyan, blue, purple, magenta). 0.3 to 0.6 looks natural
  - *note:* the color only shows where that light reaches, so 
  - 💡 dial the light size way down when using colors so it doesn't saturate the entire image
  - shadows fall back to the neutral fill
- **enable_light_2**: a second light. Fill or rim, keep it dim

### The look
- **blend**: relit vs original. 0.7 to 0.9 looks best
- **light_wrap**: how gradually light rolls into shade on the face. 0 = hard lamp
- **fill**: the floor the shadows never drop below. 0 = pitch black, 0.2 = natural

### Shadows
- **shadows**: soft / hard / off
- **shadow_amount**: how dark
- **shadow_blur**: blurs the edge. Shadow looks cut out? Raise this
- **background_shadow**: 1 = a wall right behind, 0 = a distant background with nothing to catch a shadow
- **self_shadow**: how strongly the subject shadows itself (nose, chin, hair). Needs a mask
- **relief**: how deep the scene is in 3D. More = longer, stronger shadows
- **advanced**: shows the rest (depth falloff, shadow height / length / softness, subject distance, mask dome)
 
### Mask
- Connect one and the subject throws a shadow on the wall behind it.
- **subject_distance**: how far in front of the wall. 0 = flat against it

### Outputs
- **image**: the relit image
- **shadow_mask**: white = lit, black = in shadow
- **light_layer**: the light on its own (the color shows here too)

### Quick fixes

| Problem | Try |
|---------|-----|
| Harsh, cut out | raise **shadow_blur** or **light_wrap**, lower **blend** |
| Muddy, too dark | raise **fill** or **brightness** |
| Flat | lower **fill**, move the light off center, lower **Z** |
| No shadow on the wall | connect the mask, raise **background_shadow** and **subject_distance** |
| Shadow on a far-away room | lower **background_shadow** |


## 💡 Portraits

- start with **Rembrandt** or **Soft window**
- **Warm scenes:** **Golden hour**, or **Campfire** for a low orange glow
- **Neon:** **Cyberpunk** is two colored lights. Swap the colors to taste
- **Two lights:** turn on **enable_light_2**, keep it dim (about 0.5) and cool
- **Room behind the subject?** Set **background_shadow** to 0 to 0.2 so she isn't throwing shadows on a couch ten feet away
- **Spot lights:** don't park one on the border of the stage, it messes up the cone
- ⚠️ Shadows are strong on purpose (that's why there is a **blend**)


---

**"True Nothing is. Permitted Everything is"**  
_Yoda Auditore, *Assassin's Wars*_



## Source Node 3795

**LC Notify 🔊**
- hook to any node outlet.
- plays a selected sound upon completion
- select from a list of preloaded sounds or place your own in the folder shown below



```
📂 ComfyUI/
│── 📂 custom_nodes
│   ├── 📂 ComfyUI_LC123_nodes
│   │      └── 📂 assets
│   │             └──📂 sounds
│   │                   └── any .mp3 sound
```

## Source Node 3619

### 🛑🚫✋ I ***highly suggest*** you fix the seed, run the picture, then do not change anything upstream so it does not reprocess.

- VRAM issues? See the **LC123 Performance Settings ⚙️** note.
- Turn nodes on and off in the **LC Bypasser** to the right.
- It runs left to right, top to bottom: the same order light takes through a real camera (scene, lens, film).
---
## The Look 👀

- 💡 **LC Depth FX, Bloom, Lens Profile, Film Stock** and **Film Grain** share **looks**.
- Pick the same one on each and they complement each other.
   - **LC Sharpen Pro** should be used sparingly when trying to achieve realism. It shares some of the same qualities, but is not tied into this set.  

---

## 🎯 Correct, 🔪 Sharpen, 🌫️ Depth

**LC Image Crop 🖼️🔪**
- First, so everything after it (depth, vignette, grain) lands on your final framing.
- X / Y / width / height, or free.

**LC Color Match 🎨**
- Pulls the colors back to the original loaded image after the lighting pass.
- **adain** is the most stable method.
- **skin_protect** keeps faces from shifting hue.

**LC Auto White Balance**
- Neutralizes the overall color cast. Handy when you want to flatten the color.
- **Shades of Gray** is usually the safest.

**LC Sharpen Pro 🔪**
- **🍄Upgraded**
- Before the depth blur, never after.
- **sharpen:** undoes softness instead of drawing outlines.
- **texture:** pores, fabric, hair.
- **clarity:** large-scale punch.
- **halo:** 1 = no bright or dark rims.
- 💡 Use **Lineart / Anime sharp / Illustration** for art, with **skin_protect** at 0.

**Depth Anything V2 🗺️**
- Used for Depth FX.
- Only runs when Depth FX is on.

**LC Depth FX 🌫️**
- **haze:** distant areas fade toward the image's own haze color.
- **light_wrap:** background light bleeds over the subject's edges. Kills the cut-out sticker look.
- **dof_blur:** depth of field with real bokeh. The subject never smears into the background.
- **auto_focus** finds the subject in the upper middle of the frame.
- 💡 If you want to **REALLY** dial down, hook up an **LC Person Mask 🧍** to the *focus mask* input.
   - That would be crazy 🤔

---

## 📷 Camera, Lens, & 🎞️ Film Adjustments

**LC Lift Gamma Gain**
- Lift = shadows · Gamma = midtones · Gain = highlights.
- 💡 Most of the film-look color work happens here.

**LC Vibrance**
- Boosts muted colors without frying the ones that are already saturated.
- Kinder to skin than plain saturation.

**LC Bloom**
- Switch **mode** to **Pro-Mist** for a diffusion filter in front of the lens: soft glow, gentler contrast.
- 💡 A little is dreamy. A lot is fog.

**LC Lens Profile**
- Real lens distortion, chromatic aberration and vignette (Canon 50mm f/1.8, Helios 44-2, etc.).

**LC Bloom · Halation**
- The red-orange glow film gets around bright edges. Not a pink wash.

**LC Film Stock (Color)**
- Portra, Ektachrome, Cinestill, etc.
- 💡 0.6 to 0.9 strength often looks more natural than full.

**LC Film Stock (B&W)**
- Real black and white film response, with a color filter option.
- 💡 Leave it off if you want color.

---

## 🎨 Post Production Filters

**LC Directional Blur**
- Motion blur along one angle. Drag the arrow on the node.
- **taps:** low = double exposure look, high = smooth streak.

**LC Apply LUT**
- **strength** 0.2 to 0.4 is usually plenty. Full strength is a sledgehammer.
- Leave **log** off unless the LUT was made for log footage (it will typically say so in the name).
- Get free ones [Here](https://freshluts.com/)
- Drop your `.cube` files here:
```
ComfyUI/
└── models/
    └── luts/
        ├── your_look.cube
        ├── film_emulation.cube
        └── ...
```

**LC Phone Filters 📱**
- It's Instagram filters.

**LC Film Grain**
- Always the last effect. Anything after it treats the grain as detail.
- The seed comes from the workflow, so the grain stays consistent.

**LC Text Overlay**
- Text on the final image: font, size, color, alignment, position.

**LC Watermark 💧**
- Any image as a watermark: size, location, opacity.

---

*"True Nothing is. Permitted Everything is"*- Yoda Auditore, **Assassin's Wars**




## Source Node 3861

## Overview

### 💡Cat, what did you do to all the stuff you had here? 

- [read about it here](https://civitai.red/articles/35997/sampler-scheduler-and-sigmas-what-they-actually-do-and-why-yours-might-be-wrong)

- Sigma Selector is now **Sigma_curve presets**
- Sigma Resample only really worked on the first pass, so now is **first-pass-resample**
- I couldn't drag a built sigma. Now I can.
- *Res4lyf* 😮‍💨 made it so you couldn't hook their sampler up directly. **🤡Clownsampler** is now built in 🛠️

**Dual Samplers**
- Put here specifically to deal with ControlNet bleed.
- The first pass runs with the ControlNet model conditioning, the second runs with the clean model.
- You don't need a lot of steps for the second one (around 10%). Set **step_swap** near the end and **low_pass** to **renoise**.

**VRAM and processing speed**
- Adding **Image reference edit 🖼️🔁** and **Style Transfer 👠🥂👗** will **significantly** slow down processing.
- It will still process, but it takes twice as long. The same goes for **🥅 ControlNet**.
- The more you combine, the slower it gets. **This is normal.**
- 🧀 cheese should not have holes 🤔

---
## ⚙️ Settings:

**Denoise (now up top)**
- Mainly for I2I 🖼️. Works well at higher levels. I like leaving it around 0.97 for everyday use, but it is also the first thing I go to when I want to change a pose.

**🤡 ClownSamplerSelector**
- One of the main advantages of ClownShark samplers is their **fully_implicit**, **diag_implicit** and many other **sampler** options.
-- **ClownSampler Selector:** pick any of the Clown samplers by hand. *note:* everything else in the workflow follows your choice in the *⚙️ User Settings* area.
- ⚠️ Fully implicit samplers (radau_iia_3s, etc.) call the model several times per step. Same picture, about 3x slower.

---
**LC Speed Boost (BETA) 🚀**
- Starts the picture at half size and grows it to full size partway through. About 2x faster sampling, same quality **(roughly 33% off a full run).**
- Lives on the **High Pass Sampler** only. The low pass finishes at full size.
- **auto (pick):** grows at the right step for the schedule.
- **grow_at_step:** set it yourself when auto is off. **0 = off.**
- ⚠️ The layout follows the model's trained size, so a seed frames a bit tighter with it on. Re-rendering an old seed? Set grow_at_step to 0 for that run.
- Upscale and image to image passes run as normal: their layout comes from your image.
- 🤔 **meh** factor: This changes the image slightly when turned on and off on the same seed 🌱

---
### LC Sigmas (BETA)

- **One scheduler for both passes.** The graph on the node shows the whole schedule: orange = first pass, blue = second pass, dashed = the preset before your edits. Drag the node taller and the graph grows.
- **sampler:** the green line under the graph tells you what tested best for your model (Krea 2: euler + beta57).
- **sigma_curve_presets:** the shape of the schedule. Only the settings for the one you pick show up.
  * base: a plain scheduler, picked in base_scheduler. 🥱
  * beta: the beta curve with your own alpha and beta.
  * flowmatch: the FlowMatch curve. 😎
  * **hyperbolic / gaussian:** the base curve bent by tanh, a bell curve, etc. 🤫🫙👍🏼
  * saved: any curves you decided at the time might be worth keeping, but will probably never use again 🤔
- **Drag a point on the graph to bend the curve.** smooth pulls the neighbours along (smooth_radius = how many), spike moves just that point. reset curve undoes it, save curve keeps it as a preset.
- **steps:** total steps for both passes together.
- **step_swap:** the step where the clean model takes over. For ControlNet bleed, put it near the end (steps 20, step_swap 18 = the last 10% runs clean). 0 = one pass only.
- **first_pass_resample:** stretches out the schedule for the first pass, giving it more time to build structure. 1 = off. (1.15 is my favorite)
- **low_pass:** *continue noise schedule* = the second pass finishes the leftover noise. *renoise* = the first pass finishes the picture, then fresh noise goes back up to the swap level, so the clean model has something to refine (i.e 🥅 controlNet clean-up). *Swap late* = a little clean-up, *earlier* = heavier refining.
- **denoise:** I2I. denoise_steps: full schedule = denoise covers the whole run. at step swap = the first pass only, so the second pass refines on its own.
- **sigma_shift:** leave it on use model default. Higher = more steps on composition, lower = more on detail. flowmatch and saved curves ignore it.
- **💡 Flow models (Krea 2, Z-Image, Flux 2):** beta, beta57 and simple are safe in base_scheduler. Karras, kl_optimal and linear_quadratic burn.
- ⚠️ Go easy dragging a gaussian curve down. It already keeps the noise high, and a big drag cuts the detail steps short and burns the picture.

---

**LC Detail Daemon (BETA)**
- Adds detail by telling the model there is a little less noise than there really is, so it removes a little less and keeps more fine texture.
- **amount** uses the same scale as the original Detail Daemon (1.0 = 10% less noise at the peak), but it is never multiplied by your CFG.
- **start / end** are steps, like the original: 0.15 to 0.85.
- **peak** and **exponent** do more than the amount. **peak 0** = strongest at the start of the window, on the noisy steps where it shapes things. **exponent 0** = full strength across the whole window.
- **mode:**
    - **look only** (default): crisp detail without big reshuffles.👈🏼
    - **classic:** the original. Small things shift (folds, windows, background focus).
    - **keep structure:** only the fine part of the change is kept, so the layout stays exactly where it was. About 45% slower.
- ⚠️ Samplers that add their own noise (SDE, ancestral, res_2s / res_3s, ClownShark at eta 0.5) + Detail Daemon = specks. Lower the amount or pick a noise-free sampler.

---

**LC Stop 🛑**
- When turned on, the generation stops here. It lets you make changes before committing to the upscalers, detailers, etc.
- Change the settings after it based on how your image came out, then hit **⏯️**.
- My favorite low VRAM trick.
- 💡⚠️ **If you have a random seed turned on, it will keep starting from scratch. Make sure to fix the seed!**

**Notify 🔊**
- Makes a sound when it gets to this point, so you don't have to sit there and watch it.
- You're welcome 😉

---

**Best LC Sigmas Settings**
| Model | sampler + scheduler_shape | steps | step_swap (ControlNet) | Detail Daemon amount (look only) | Notes |
|---|---|---|---|---|---|
| **Krea 2 Turbo / Krealism** | euler + beta57 | 8 | 7 | 1.0 | The everyday setup |
| **Krea 2 Raw** | euler + beta57 | 20 - 30 | 18 - 27 | 0.5 | More steps = it hits harder |
| **Z-Image Turbo** | uni_pc + simple | 8 - 9 | 8 | 0.75 | Takes detail the best |
| **Flux 2 Klein** | uni_pc + simple | 4 | off | off | Too few steps: it shifts the light instead of adding detail |
| **SDXL / Illustrious / Pony** | dpmpp_2m + karras | 25 - 30 | 23 - 27 | 0.75 | Karras is fine here, not on flow models |

**Best Detail Daemon Settings**
| Preset | amount | start | end | peak | exponent | mode | Recommended for | Notes |
|---|---|---|---|---|---|---|---|---|
| **Balanced** (default) | 1.0 | 0.15 | 0.85 | 0 | 0 | look only | Everyday use | The tested setting |
| **Gentle sharpen** | 0.5 | 0.20 | 0.80 | 0.5 | 1 | look only | Portraits, skin | Barely moves anything |
| **Original look** | 0.5 | 0.15 | 0.85 | 0 | 0 | classic | The old Detail Daemon feel | Small things shift |
| **Keep layout** | 0.5 | 0.15 | 0.85 | 0 | 0 | keep structure | When nothing may move | About 45% slower |
| **Smooth** | -0.5 | 0.15 | 0.85 | 0 | 0 | look only | Busy or grainy renders | Negative = smoother, less detail |

### 💡 Quick Tips:
- **peak** and **exponent** at 0 is where the punch comes from. Raise them for a gentler sharpen.
- **amount** is the original Detail Daemon's scale: 1.0 = 10% less noise at the peak.
- **classic** and **keep structure** hit harder than look only: start them at half the amount.
- **start / end:** leave the last steps alone, or noise stays in the image.
- 4-step models: not worth it.


## Source Node 3893

- Krea 2 inpaint and outpaint with **yijunwang2's AnyPaint LoRA**, done the way it was trained.

- **[krea2-anypaint LoRA](https://huggingface.co/yijunwang2/krea2-anypaint)**

---

### ✋ How to use

### 🎚️Choose inpaint or outpaint from the toggle. 
- ⚠️ both will populate, but only the one selected will work

**Inpaint 🖌️**

- Run once so the picture shows on **LC Create Mask**, then paint over what you want changed 
   - set pencil or point mode. 
   - block on empty mask prevents it from processing until a mask is drawn

**Outpaint & Rotate**

- Drag the edges out and rotate the image 
- Write the prompt for the **whole** wider picture, including what fills the new sides.

**Prompting ✍🏼**
- base vs anypaint prompt
   - if you are just outpainting, base prompt works okay
   - for inpainting, you must use the anypaint prompt
- 💡instead of *"show her legs"* when extending the image downward, write **"pink haired woman sitting on a couch wearing a pink sweater and white lace panties"**  


---

**Settings worth touching**
- **boundary_px:** 32 is the trained value. Raise it if a seam ever shows.
- **padding (inpaint):** more = the model sees more of the scene around the mask.
- **vlm_reference:** leave on.


## Source Node 3980

## Krea 2 / Krealism: best realism settings ⚙️📉😈🚀

- This workflow puts **ModelSamplingAuraFlow (shift 4)** in front of the model. At shift 4, set the **scheduler to simple**. beta57 at shift 4 gives grain, crunchy skin and inked-looking eyes, even in one pass (tested side by side, same seed).
- beta57 is only the pick at Krea 2's own shift (1.15), with no AuraFlow node in front.
- **The green line under the LC Sigmas graph checks the shift and warns you.**
- If the eyes still look painted after this, check the **Face / Eyes Detailers** next. They redraw exactly that area.

---

**LC Sampler Configure ⚙️**

**total_steps**
- **8:** Turbo speed. Fine, a touch less finish.
- **10 (realism pick):** what V25 runs.
- **12 - 16:** more polish. Detail Daemon hits harder here, so lower its amount.
- **20 - 30:** Krea 2 Raw only.

**step_swap**
- **0:** one pass, no second sampler.
- **6 of 10 (realism pick):** the last 4 steps run on the low pass, where LC Detail Daemon works.
- **8 of 10:** only 2 low pass steps. Detail Daemon barely gets a look in.
- 💡 For 🥅 ControlNet bleed, swap late so the clean model only touches the finish. I typically do the last 2-3 steps only.

**detailer_steps**
- Feeds the Face / Eyes / Hand Detailers, not the main render.
- **4:** a light touch.
- **8 (realism pick):** a full redraw of the face area.

**denoise**
- **0.95 (realism pick):** what V25 runs. A sliver of the empty latent stays. Harmless.
- **1.0:** a new picture from scratch. Same look.
- **0.5 - 0.7:** image to image, a real change.
- **0.3 - 0.4:** image to image, a light polish.

**cfg_1** (high pass)
- **1:** flat, Turbo-style.
- **2 (realism pick):** enough prompt grip without cooking the skin.
- **3:** punchier color and contrast. Skin starts to look done up.
- **4+:** burns.

**cfg_2** (low pass)
- **1 (realism pick):** the finish follows the picture, not the prompt.
- **1.5:** a little more contrast in the last steps.
- **2:** only if the low pass is a different model doing a real redraw.

**sampler_name**
- **euler (realism pick):** clean and predictable with Detail Daemon.
- **dpmpp_2m:** a bit sharper. Fine with simple.
- **uni_pc:** works, a little softer.
- **euler_ancestral / anything _sde:** they add their own noise. With Detail Daemon that means specks.

**scheduler**
- **simple (realism pick at shift 4):** photographic skin and eyes.
- **beta57:** only at Krea's own shift 1.15. At shift 4 = grain and crunch.
- **normal:** close to simple, a touch more detail time.
- **beta:** like beta57, leans into the low end. Same warning.

---

**LC Sigmas 📉**

**sigma_curve_presets**
- **gaussian (realism pick):** what V25 runs. Keeps the noise high a little longer. With base_scheduler simple and first_pass_resample 1.15.
- **base:** the plain scheduler from Sampler Configure (simple). A touch crisper, a touch less soft light.
- **beta:** your own alpha / beta. Higher alpha = more steps on composition, higher beta = more on detail.
- **flowmatch / hyperbolic / saved:** other curve shapes. flowmatch and saved ignore the model's shift.

**denoise_steps**
- **at step swap (realism pick):** denoise covers the high pass only, then the low pass refines on its own.
- **full schedule:** denoise covers the whole run. No visible difference in testing.

**low_pass**
- **continue noise schedule (realism pick):** one schedule over two samplers.
- **renoise:** the high pass finishes, fresh noise goes back in, the low pass refines like a detailer. Use it for ControlNet clean-up with a clean model on model_2.

**scheduler_shape_2**
- **same as first (realism pick):** one curve start to finish.
- **simple / normal:** a different curve for the low pass only. Rarely worth it.

**first_pass_resample**
- **1.15 (realism pick):** a few more high pass steps on the same path.
- **1.0:** off.
- **1.5+:** slower, more high pass polish.

**sigma_shift**
- **use model default (realism pick):** here that is the AuraFlow 4.
- **custom 1.15:** Krea's own shift. Then beta57 is the better scheduler again.
- **custom 2 - 3:** more steps on composition, less on detail.
- **by image size:** Flux-type sampling only. Behind ModelSamplingAuraFlow it does nothing.

**gaussian settings** (only with gaussian)
- **mean 0.04 / std 1 / transform (realism pick):** what V25 runs.
- **modulate:** the V23.2 bend. A little softer.
- **lower std (0.5):** bends the curve harder.
- **cdf / pdf:** other bends. Test on a fixed seed.

**Curve editing** (drag the graph)
- **edit_mode smooth (pick):** pulls the neighbours along. **smooth_radius 1.5** = about 3 steps.
- **spike:** moves one point only.
- **reset curve:** back to the preset. **save curve:** keeps it as a preset.
- ⚠️ Go easy dragging a gaussian curve down. It already keeps the noise high, and a big drag cuts the detail steps short and burns the picture.

---

**LC Speed Boost 🚀**

- Lives on the **High Pass Sampler** only. About half the sampling time, same VRAM, same detail (roughly 33% off a full run).
- **auto (realism pick):** switches to full resolution at the right step.
- **grow_at_step:** set it yourself when auto is off. **0 = off.**
- ⚠️ A seed frames a bit tighter with it on. Re-rendering an old seed? Set grow_at_step to 0 for that run.
- 💡 Hunting seeds? Leave it on, so the seed you pick frames the same in the final.

---

**LC Detail Daemon 😈**

**Where it goes**
- **Low Pass Sampler (realism pick):** detail is made in the last steps, and the layout stays put.
- **High pass:** it pushes the layout around and the detail comes out softer.
- *note:* its window follows the sampler it's plugged into. `sigmas` only draws the graph.

**amount**
- **0:** off.
- **0.5 (realism pick):** what V25 runs (0.53). A clean lift.
- **1.0:** crisp detail with look only.
- **1.5+:** crunchy. At 12+ steps, come down.

**start**
- **0:** works from the very first low pass step.
- **0.15 (realism pick):** a breath in, then full strength.
- **0.3:** later, lighter.

**end**
- **0.7:** stops early, softer finish.
- **0.85 (realism pick):** leaves the last step clean.
- **1.0:** runs to the end. The last step gets grainy.

**peak**
- **0 (realism pick):** strongest at the start of the window.
- **0.5:** strongest in the middle.
- **1:** strongest at the end. Grainier.

**exponent**
- **0 (realism pick):** full strength across the whole window.
- **1:** a smooth bell, gentler at the edges.
- **2+:** a narrow spike around the peak.

**mode**
- **look only (realism pick):** crisp detail without reshuffles.
- **classic:** the original Detail Daemon. More detail, small things shift. Start at half the amount.
- **keep structure:** classic, but the layout cannot move. Two model calls per step (slower).




## Source Node 4041

## LC VOSR2 Upscale🧩

**What is it?**

- An upscaler built for *speed* and low VRAM, with the highest quality possible.

- It uses a dedicated upscale model (VOSR 2.0) that sharpens and adds fine detail without redrawing the picture.

- 💡Hook it up after my detailers with the pipe version. It passes along what the detailers already fixed, so LC Skin Upscale and LC Skin Texture don't turn skin pores into freckles or craters.
---

### Speed and size chart*

| upscale_by | Output size | Time | GPU memory |
|---|---|---|---|
| 1.5x | 1596 x 2028 | 2.8 s | 4.7 GB |
| 2x | 2128 x 2704 | 4.4 s | 4.8 GB |
| 3x | 3192 x 4056 | 8.6 s | 5.1 GB |
| 4x | 4256 x 5408 | 16 s | 5.7 GB |
| 6x (3x + 2x) | 6384 x 8112 | 46 s | 8.4 GB |
| 8x (4x + 2x) | 8512 x 10816 | 75 s | 12.0 GB |

**All tests based on a 1064x1352 render on an RTX 5090, warm.*

**⏱️ Time will vary by card, but the output size will not. About 5 GB covers 1.5x - 3x, so it can almost run on a 🥔**

---

**Settings ⚙️**

- **tile_size:** 512, what it was trained at. Leave it.
- **vae_tile_size:** lower = less VRAM, a little slower.
- **seed:** only changes the finest grain.
- **protected:** the detailers' areas at the new size. Wire it into **protect_mask** on LC Skin Upscale and LC Skin Texture so they do not add skin detail twice.
- 👋🏼 **The first run downloads the weights (about 6.5 GB) into `models/vosr2`.** This takes a few minutes.

## Source Node 4042

**LC Smart Detailer 🩹**
- Finds the face with SAM 3, redraws it at full detail, and blends it back in.
- Runs **before** the upscale, on the small picture, where it is fast and sees the whole face.
- **prompt:** "Face". Add **:1** (`Face:1`) for only the biggest face.
- **threshold:** 0.5. Lower finds more (and more wrong things).
- **grow:** 4 - 8. **feather:** 8 - 12.
- **padding:** 64 - 128. More = the model sees more of the scene around the face.
- **inpaint_resolution:** 1024.
- **denoise:** 0.3 - 0.35. Higher starts adding blotches and freckles, then redraws a different face.
- **blend:** 1. Want a lighter touch? Lower the denoise, not the blend.
- **cfg:** 1. **tone_match:** on.
- **inpaint_positive:** leave it empty, the main prompt is used.
- ⚠️ Do not use "detailed realistic skin". In Krea 2 that means "Hey! Make giant pores and blotches!!"


## Source Node 4054

**LC Natural Look 🍃**
- Takes the AI look out without making the picture dull.
- Pulls back only the loudest colours, calms orange and plastic skin, rolls the highlights off instead of clipping them, and cuts the glossy glow while lifting fine texture.
- Your black point, contrast and brightness stay where they were, with a whisper of grain on top.
- Goes **last** in post, after the LUT, so the grain sits on top of everything.
- **strength:** 0.3 - 0.6 for most renders.
- **skin:** how much orange / plastic skin is calmed, on top of strength. 0 = skin untouched.

## Source Node 4059

**Hands 🤲🏼**
- for some reason, Krea2 gives me static on hands. I've spent too many hours working on the issue.
- **You need to prompt for them or do not use this** "Detailed hands and fingernails". "red nail polish"
- 💡I only use this when I want jewelry, nail polish,or I keep getting weird fingers from the 🥅controlnet 

## Source Node 4062

## ⚡ LC Model Optimizer (loader + speed-ups)

**Model Optimization Report**

- The System & Model Optimization Report tells you what suits your machine.
- The LC Model Optimizer sets it up for you. It replaces your model, text encoder and VAE loaders.

**LC Model Optimizer ⚡**

*How it works*

- Pick the base model and a goal (Quality / Optimal / Fast, same as the report).
- Every file defaults to ★ Recommended: the file the report picked for this machine. No report yet? Comfy's own default files, and a 💡⚠️ banner on the node telling you to run the report first.
- Click a file to browse your folders, with a search box. The top of the list:
    - **★ Recommended** (and the actual file name it will use). **★⬇** means it isn't on disk yet: click it to download it.
    - **★ My releases** for that base model (e.g. ★ Krealism V3.1), in the format the report recommends for your goal.
    - **★ Author pick:** the file this workflow's author chose, when there is one.
    - **From checkpoint / None**
    - **⬇ Download:** recommended files you don't have yet. Nothing downloads unless you pick it. It downloads on the next run, then the picker switches to the real file name.
    - **On disk for this model:** your files that match the base model, grouped by model › version › format.
    - Then all your folders, so custom models work too.

**Pick your own files.**
- Finetunes work too: pick your own file and it still gets the speed-ups.
- **Custom** (any other model): ★ Recommended, downloads, estimates and file checks show as unsupported (we have no data for it). The speed-ups still apply.
- clip_type (Custom only): how the text encoder loads. auto works when the encoder matches one of the models above; otherwise set it (e.g. chroma for Chroma).
- GGUF: loads through ComfyUI-GGUF. A GGUF it refuses (e.g. a krea2 tag) falls back to the calcuis gguf pack if you have it.

**Speed-ups (Auto)**

- Attention: Sage (or Flash) only if it passed the report's test on this machine.
    - ⚠️ Don't put --use-sage-attention in your .bat. It forces Sage on every model, and some (e.g. Krea 2 image edit) give black images with it. Leave it out and let the node turn Sage on per model. The node shows a ⚠️ when the flag is on.
- **Spectrum** (MOSS Image and Krea 2): built in, nothing to install. It forecasts some steps instead of running them (MOSS about 1.7x, Krea 2 Turbo about 1.35x, Raw about 1.6x).
    - auto = Optimal and Fast goals. The first 20% of the steps always run (the layout forms there) and it sits out runs under 8 steps.
    - Set spectrum to off to opt out, even on Auto. When it's on, it replaces the step cache.
- Comfy Kitchen: used on its own for int8 / fp8 / nvfp4 files. The node just tells you if it's working.
- fp16 accumulation and Step cache (EasyCache): Fast goal only. The step cache only when it's worth it (20+ steps).
- qwen21_cache (Qwen-Image 2.1 only): where its cache lives. auto = lossless, int8 on the Fast goal or cards under 16 GB.
- Manual: set speed_ups to Manual and pick each one yourself, torch.compile included.

**The status panel**

- **Each file:** ✅ on disk · ⬇️ downloads X GB (you picked it) · ★⬇ not on disk, click it to download · 📦 from the checkpoint.
- **Each speed-up:** will apply / applied, or ➖ and why not.
- Estimated time per step on YOUR machine, whether it fits on the card, and Run or Open Report (shows the saved report, or runs one if there isn't one yet).
- ⚠️ Mismatch hints: a text encoder or VAE that doesn't belong to the base model (e.g. Qwen3 8B on Krea 2) gets a warning. It is read from the file header, nothing loads. It still lets you use it: a hint, not a block.


## Source Node 4072

*I just put this here because I hate empty space 🤔*

-💡**Timestamp** is useful if you like to track by date, but it sucks when you want to track by workflow. 
- prefix in path just adds your name to the subfolder, so you wind up with 

**Folder Locations**


```
📂 ComfyUI/
├── 📂 output/
│   ├── 📂 Drafts/
│   │   ├── Krea Pro_00001_.png
│   │   ├── Krea Pro_00002_.png
│   │   └── ...
│   ├── 📂 Metadata/
│   │      └── 📂 Krea Pro_2026-10-10/
│   │             ├── Krea Pro_2026-10-10_00001.png
│   │             ├── Krea Pro_2026-10-10_00002.png
│   │             └── ...

## Source Node 4076

### This node is designed for comparison of images across workflows and seeds.
-  This image transfers across Comfy, so if you have several workflows open, you can view it on both. 

**Two Options**
- Hold last Image (will refresh after every generation)
- hold until cleared.
- can be plugged into an image compare node


## Source Node 4094

## LC Image Denoise
- Kills decode grit so the skin nodes after it do not amplify noise.
- **mode: smart** (default) measures the noise in each image, so the same settings work on clean and noisy renders. **legacy** is the old edge-gated blur.
- **luma:** how hard grain is cleaned. **chroma:** color blotches and rainbow speckle. Raise chroma first, it costs the least detail.
- **keep_detail:** brings back pores and hair where they stand above the noise. Lower it if grit comes back.
- **strength:** 0 = original, 1 = fully denoised (0.75 default).
- **noise_report** tells you how noisy each image actually was. Low number? Leave it alone.

### LC Person Mask 🧍(Optional)

**It's optional.** If all you care about is faces, then you do not need it. The node will find them by itself. It will also grab skin about 50% of the time. However, if you want **all** skin and make sure it misses clothes, then use it.
**Settings**
- **engine: mediapipe**, **face** + **body**, **remove_features** on. Mediapipe's body includes torso and neck skin (segformer's is arms and legs only).
- **remove_features** cuts eyes, brows, lips and teeth out with SAM 3, so the nodes below never smooth or texture them.


## LC Skin Master ✨

**What is it?**
- Your whole skin chain in one node: grit, pores, blemishes, lines, freckles, eyes, skin tone and colour. Each one done once, in order, on one skin map.

- 💡Plug the **skin_mask** into **LC Sharpen Pro**, so skin_protect covers all the skin instead of the part a colour guess finds.
- ✋ **First run downloads about 80 MB** (face finders) into `models/facexlib`.

**Settings ⚙️**

**Presets**: 
- **Natural** for every day. 
- **Soft Beauty** for images with makeup.
- **Editorial Detail** for close-ups (sharp 🗡️)
- **Real Skin Restore** for plastic skin
- **Weathered** for character (my favorite in most cases)
- **Sun-Kissed** for freckles. 
- *Moving a slider switches to Custom.*

**Sliders:**

- **pores**: 1 = as it is. Keep it at 1 or more with **pigmentation**, or the freckles look painted on.
- **add_pores**: for skin that has none. Skin with detail gets less on its own.
- **wrinkles**: below 0 softens, above 0 deepens the lines already there.
- **warmth**: below 0 calms orange AI skin.
- **eye_detail**: 0.5 default, 1.0 is the top.


---
**Credits:**

Skin finding and the retouch adapted from sd-living-skin by sca-285 (MIT) [Here](https://github.com/sca-285/sd-living-skin)



## Source Node 4101

## Note: on several nodes I doubled the amount of adjustment, so the old 0.5 becomes 0.25

- Depth
- Bloom
- Lens
- Lut
- Natural Look

## Source Node 4127

**Remember back in the SDXL days when you could weight a tag when the prompt was being stubborn?**  
Yeah, me too 🤔

## How to use:

- It remembers the last prompt until a new one comes in. 
- **Use new** will allow you to edit the prompt, or you can just hit *run* again and it uses what is displayed
- just click on a word and it **Highlights**  
- drag the slider above to set the weight
- hit **▶️Run** (main queue) to use that prompt 📝

## Source Node 4130

# Total nodes

**257 nodes** across 5 packs. Deprecated nodes are listed but not counted.

| Pack | Nodes | Version | Link |
|---|---|---|---|
| LC123 | 162 | v1.56.4 | [Repo](https://github.com/lonecatone23/ComfyUI_LC123_nodes) |
| LC AV | 27 | v0.5.21 | [Repo](https://github.com/lonecatone23/ComfyUI_LC_AV_nodes) |
| LC MaskMaker | 30 | v0.29.8 | [Repo](https://github.com/lonecatone23/ComfyUI_LC_MaskMaker_nodes) |
| LC Vision | 12 | v1.6.27 | [Repo](https://github.com/lonecatone23/ComfyUI_LC_Vision_nodes) |
| LC ModelBuilder | 26 | v0.7.4 | [Repo](https://github.com/lonecatone23/ComfyUI_LC_ModelBuilder_nodes) |

---

## LC123 v1.56.4

[github.com/lonecatone23/ComfyUI_LC123_nodes](https://github.com/lonecatone23/ComfyUI_LC123_nodes)

| Node | What it does |
|---|---|
| **CivitAI 🚩🔪** | Strips flagged terms from a prompt using a compliance list, as an aid only (you are still responsible for CivitAI's terms). Off until you switch it on. |
| **LC Advanced Folder 📂** | Builds separate filename and path outputs for Image Saver style nodes, with optional prefix-in-path and timestamp. |
| **LC Anima Box Prompt 🔲** | Regional prompting for Anima: draw boxes in LC Bounding Boxes and write each one like a normal prompt; the main prompt is the scene. No left / right words needed. Wire it between the model and the sampler. Needs Anima Regional Conditioning; the Regional LLLite patch downloads on first use. |
| **LC Anima Regional Inline Canvas** | Paint RGB regions on the node and get a separate conditioning and mask for each region, for Anima regional prompting. |
| **LC Any Empty Bool** | Outputs true if any connected input is empty, muted or bypassed. |
| **LC Any Empty Float** | Runs the same empty test as Any Empty Bool and outputs an empty and a not-empty float. |
| **LC Any Empty Int** | Runs the same empty test as Any Empty Bool and outputs an empty and a not-empty integer. |
| **LC Any Index Switch** | Passes through the input at the chosen index and ignores the other slots. |
| **LC AnySwitch** | Picks the first connected input out of 2 to 20 and locks to its type. |
| **LC Apply LoRA Stack 🎚️** | Applies a LORA_STACK from LC LoRA Loader Stack (or any pack) to model and/or clip. |
| **LC Apply LUT** | Applies a .cube 3D LUT from models/luts with a strength from 0 to 2. Starts on LC Crushed Blacks at 0.3. |
| **LC Aspect Ratio Pipe (In/Edit)** | Packs image, mask, size, latent, batch and resolution into an LC_PIPE, or edits one, overwriting only the wired sockets. |
| **LC Aspect Ratio Pipe Out** | Unpacks the aspect ratio fields of an LC_PIPE into separate sockets and passes the pipe on. |
| **LC Auto White Balance** | Corrects white balance automatically with a choice of algorithm, a strength blend and a before/after wipe. |
| **LC Basic Scheduler** | Outputs sigmas for the full step count (no denoise), made to feed LC Split Sigmas (Advanced) for dual-pass sampling. |
| **LC Batch Image 🖼️** | Batches images from auto-growing slots, ignoring muted or missing ones and resizing later images to the first. |
| **LC Bloom** | Adds a glow from the bright areas in Bloom, Pro-Mist (diffusion filter) or Halation (film edge glow) mode. |
| **LC Boolean** | Turns a boolean, int or float into a clean true/false and shows it on the node. |
| **LC Boolean Flip** | Outputs the opposite of its toggle. |
| **LC Boolean Switch** | Picks the on_true or on_false input (any type) based on a boolean. |
| **LC Boolean Value** | A plain boolean toggle you can wire anywhere. |
| **LC Bounding Boxes 🔲** | Draw boxes on a picture for Flux 3 or MOSS Image: name each box, pick new, change, move or remove, and describe the result. For MOSS a box can be a character and get its own palette. Works in classic and Nodes 2.0. |
| **LC Bypass Relay** | Gathers nodes on its left so a hub can mute or bypass all of them together through OPT_CONNECTION. |
| **LC Bypasser Panel** (JS only) | A widgets-only remote for LC Bypasser, LC Mute or LC Groups Bypasser. |
| **LC Bypasser** (JS only) | Bypasses linked nodes from one place with toggles or BOOLEAN inputs. |
| **LC Chromatic Aberration** | Shifts the RGB channels apart to fake lens fringing, with pixel amount and direction per channel. |
| **LC Color Match 🎨** | Matches an image's colors to a reference (AdaIN / mean-std) with optional skin protection and mask. |
| **LC Combo Selector** | A dropdown that mirrors the options of another node's combo (sampler, scheduler, etc.) when wired into it. |
| **LC Control Panel 🎛️** | Up to 16 sliders and on/off switches on one node, each on its own output. The gear on a row sets its type (number or boolean), name, range, step and INT or FLOAT. A new row plugged into a number or boolean input copies that input's settings. |
| **LC Custom Combo** | Builds your own list of options and outputs the chosen text and its index. |
| **LC Custom Combo Panel** | A remote control that picks the choice for an LC Custom Combo from another spot. |
| **LC Denoise 💉** | Injects latent noise scaled to 1 minus your denoise value, using the same denoise you give the sampler. |
| **LC Depth FX 🌫️** | Uses a depth map for atmospheric haze, light wrap and depth of field with real bokeh, with shared looks. |
| **LC Detail Daemon (BETA)** | Adds fine detail by hiding a little of the noise from the model over a window of the steps, on the original Detail Daemon schedule. Look only (default), classic and keep structure modes. Sampler version. Goes on the low pass sampler. |
| **LC Detail Daemon (model) (BETA)** | The same Detail Daemon as a model patch, for a plain KSampler. |
| **LC Detail Pipe Out** | Unpacks the detailer settings (models, prompts, seed, cfg, sampler, scheduler, steps) from an LC_PIPE. protect_mask (bottom): the areas the pipe detailers redrew. |
| **LC Dimension Resize 📐** | Adds, subtracts, multiplies or divides width and height by one value and rounds the results to integers. |
| **LC Directional Blur** | Motion blur along one angle and length, set by dragging an arrow on the node. |
| **LC Dynamic Overlay** | Overlays image B on image A and lets you adjust the opacity on the node after one run without regenerating. |
| **LC Easy Folder 📂** | Builds a filename_prefix for the native Save Image node and creates the folders. |
| **LC Film Grain** | Adds film grain with amount, contrast, size and mono or color options. |
| **LC Film Grain (Video) 🎞️** | The same grain for a whole clip: GPU, a few frames at a time, with a progress bar. Grain sized to the video, so it survives compression. |
| **LC Film Stock (B&W)** | Gives a black and white film look from presets with a strength blend. |
| **LC Film Stock (Color)** | Gives a color film look from presets (toe, shoulder, gamma) with a strength blend. |
| **LC Float Compare** | Outputs the larger or smaller of two floats. |
| **LC Flux 3 Layout Prompt 🗺️** | Adds the boxes to a Flux 3 prompt as the table the model was trained on. Write <1>, <2> in the prompt for box 1, box 2. |
| **LC Flux 3 Reference Latent 🖼️** | Up to 4 reference pictures for Flux 3 on the positive and negative, the negative the model wants and the latent size. |
| **LC Get Image 📐** | Reads an image's width, height, megapixels, longer side, batch size and aspect ratio. |
| **LC Groups Bypasser** (JS only) | Bypasses whole groups from one place, with one toggle per group. |
| **LC Image Adjust** | Basic color grade (hue, saturation, brightness, contrast) with a mild sharpen or soften. |
| **LC Image Batch From Folder 📂** | Loads a whole folder as one batch in alphabetical order, with max_images and start_index. |
| **LC Image Compare 🔎** | Compares large batches of images with a compact dropdown and a stable image area. |
| **LC Image Crop 🖼️🔪** | Crops by dragging a box and handles on the node, with an optional aspect lock. |
| **LC Image Denoise** | Smart denoise with blur strength, edge preservation and a blend. |
| **LC Image Desaturate** | Desaturates toward grayscale with a factor and a luminance method. |
| **LC Image Grid 🖼️** | Arranges a batch of images into a grid with optional gap, outline and border. |
| **LC Image Label** | A floating image sticker with drag-and-drop upload for annotating a workflow (no sockets). |
| **LC Image Pass** | Passes an image straight through. Turned off, the next node sees nothing on that input and runs without it. |
| **LC Image Ref Pipe In 🖼️** | Bundles up to 16 reference images into one pipe, with sockets that grow like Text Encode Qwen Image 2.1. |
| **LC Image Ref Pipe Out 🖼️** | Unpacks an image ref pipe back into image_1 to image_16 in their original slots, pipe first. |
| **LC Image RGB** | Offsets each color channel separately with an overall strength. |
| **LC Image Split 🖼️** | A before/after wipe on the node whose output is the baked split for saving, with your own divider width and colour. |
| **LC Image Stitch Multi 🖼️🪡** | Stitches images side by side or stacked from autogrow slots, with match size, align and an optional gap. |
| **LC Image to Total Megapixels 📐** | Scales an image to a total megapixel count and outputs the resulting resolution. |
| **LC Image-Mask Resize 📐** | Resizes an image and/or mask to a preset, custom size, multiplier or megapixel count, in multiples of divisible_by. |
| **LC Int Compare** | Outputs the larger or smaller of two integers. |
| **LC Int Split** | Splits a total into a + b at a fractional split point, so a + b always equals the total. |
| **LC Invert Boolean** | Coerces a boolean, int or float and outputs the opposite. |
| **LC Is Bypassed / Muted** | Outputs true if the node wired into it is bypassed or muted, read live without queuing. |
| **LC Join Strings 🔗** | Joins multiple strings with a delimiter and skips the empty ones. |
| **LC Krea2 Regional Inline Canvas** | Paint RGB regions on the node and get regional conditioning using the krea2 CLIP type. |
| **LC Label 🏷️** | A floating text label for annotating a workflow, with fonts, color, outline and shadow (no sockets). |
| **LC Last Image Holder** | Keeps the last generated image for before/after comparison, even after disconnecting. Hold until seed change keeps the first image of a seed to compare tweaks against. |
| **LC Lens FX (deprecated)** | Hidden from search. Old workflows still run it. Use Lens Profile, Vignette and Film Grain instead. |
| **LC Lens Profile** | Applies or corrects a named lens profile with adjustable strength. |
| **LC Lift Gamma Gain** | Grades shadows, midtones and highlights with lift, gamma, gain and offset. |
| **LC Lighting Control V2 🔦** | Relights an image with one or two spot or sun lights, warmth, color gels and hard or soft cast shadows. |
| **LC Lighting Control 🔦 (deprecated)** | Old workflows still run it. Use LC Lighting Control V2 instead. |
| **LC LoRA Loader Stack 🎚️** | Builds the same LoRA list as LC LoRA Loader, output as a LORA_STACK. |
| **LC LoRA Loader 🎚️** | Applies any number of LoRAs from one node, with enable, strength and drag-to-reorder per row. |
| **LC LoRA Loader (single) 🎚️** | One LC LoRA Loader row (on / off, folder picker, strength, Info) for a turbo or style LoRA on its own spot. Model only, no add or remove. |
| **LC Mask Pass** | Passes a mask through. Turned off, the next node runs with no mask. Use it instead of bypassing the node that makes the mask. |
| **LC MiniMax H3 Pipe** | Packs or edits an H3 pipe holding the prompts, references and settings for MiniMax H3. |
| **LC MiniMax H3 Pipe Out** | Unpacks an LC MiniMax H3 pipe into its separate sockets. |
| **LC MiniMax H3 Pipe Out V2** | Unpacks an H3 pipe V2, adding prompt, steps, cfg, seed, sampler and scheduler outputs. |
| **LC MiniMax H3 Pipe V2** | Packs or edits an H3 pipe V2, which also carries prompt, steps, cfg, seed, sampler and scheduler. |
| **LC Model Info ℹ️** | Wire any MODEL in: it follows the wire upstream (LoRA loaders, merges, LC Model Optimizer) and reads each file's header only. Shows the workflow a save node baked in (base models, LoRAs with strengths, merges), Kohya training info and trigger tags, card fields, GGUF type. Live on the node, no queue needed. The model passes through. |
| **LC Model Optimizer (pipe) ⚡** | The same as LC Model Optimizer, plus an LC_PIPE out (model 2 carries Ideogram 4's second model). |
| **LC Model Optimizer Video (pipe) ⚡** | The same as LC Model Optimizer Video, plus an LC_PIPE out (vae 2 carries the audio VAE). |
| **LC Model Optimizer Video ⚡** | The video version: model, text encoder, video and audio VAE and latent upscaler for MiniMax H3 and LTX 2.5 / 2.3. On H3, Spectrum and Veda can be switched on when they are installed (spectrum / veda widgets). |
| **LC Model Optimizer ⚡** | Loads the model, text encoder and VAE that suit your card, with the speed-ups that work on it. Downloads recommended files on the first run; GGUF models load through the gguf pack by calcuis. Covers Krea 2 (Turbo and Raw), SDXL, Illustrious, Pony and more, plus Custom for any other model. Built-in Spectrum on MOSS Image and Krea 2 (spectrum widget to opt out). |
| **LC MOSS Layout Prompt 🗺️** | Turns the boxes into MOSS Image's layout prompt: objects, characters and text with their own caption and palette, right where you drew them. Adds canvas (single, multi panel, collage), medium tags and palette, and outputs the size the boxes were drawn on. |
| **LC Mute** (JS only) | Works like LC Bypasser, but Off mutes the linked nodes instead of bypassing them. |
| **LC Natural Look 🍃** | Takes the AI look out: pulls back only the loudest colours, calms orange and plastic skin, rolls the highlights off, cuts the glossy glow and lifts fine texture (flat skin left out), with your black point, contrast and brightness kept and a whisper of grain. |
| **LC Negative** | A negative prompt text box. |
| **LC Node Snapshot 📋** | Reads another node's widgets and outputs the selected value, all lines, or JSON. |
| **LC Note 📝** (JS only) | A markdown note that translates into ComfyUI's 14 languages on click through LC Vision, and shows @[card](link) lines as link cards. |
| **LC Notify 🔊** | Plays a chosen sound when the node runs (always, on empty queue, or never). |
| **LC Phone Filters 📱** | 37 phone-app filter presets (1977, Aden, Brooklyn, etc.) with strength and an on-node wipe. |
| **LC Photo Style 📷** | Gives an image a phone-camera look from a style preset, with sliders and a strength blend. |
| **LC Pipe (in/edit)** | Packs values into an LC_PIPE, or merges overrides into an existing pipe. |
| **LC Pipe Combine** | Edits the top pipe with a second pipe: whatever the edit pipe carries overwrites the top one, everything else rides along. |
| **LC Pipe Out** | Expands an LC_PIPE into individual sockets and passes the pipe on. protect_mask (bottom): the areas the pipe detailers redrew. |
| **LC Preview Image 🖼️** | Previews an image and sits quietly instead of erroring when nothing arrives. |
| **LC Preview Mask 🎭** | Previews a mask and sits quietly instead of erroring when nothing arrives. |
| **LC Prompt List 🗒️** | One prompt per line, sent out as a list: every line runs as its own generation. Blank lines and lines starting with // are left out. Replaces CR Prompt List (same inputs and outputs). |
| **LC Prompt to Conditioning + Zero** | Encodes a prompt into conditioning and also outputs a zeroed copy for the negative. |
| **LC Reference Latent** | Attaches up to eight reference latents to conditioning. Chain more than one and they add up. |
| **LC RTX Super Resolution ⚡** | NVIDIA RTX Video Super Resolution on pictures or video frames: upscale up to 4x, upscale a clean source, denoise or deblur. Quality LOW to ULTRA, scale or megapixels, strength. Shows an Install RTX support button when nvidia-vfx is missing. |
| **LC Sampler Configure** | Central dual-pass sampler settings: steps, swap point, detailer steps, denoise, CFGs, sampler and scheduler. |
| **LC Sampler Configure (pipe)** | Dual-pass sampler settings with an optional pipe in and a pipe out. |
| **LC Sampler Configure Pipe Out** | Unpacks an LC_PIPE into the sampler configure sockets, plus the latent. |
| **LC Sampler Configure Simple** | Single-pass sampler settings with one CFG and no step swap. |
| **LC Sampler Configure Simple (pipe)** | Simple sampler settings that read from and write to an LC_PIPE. |
| **LC Sampler Scheduler ⚙️** | Pick the sampler and scheduler once and wire them to every KSampler, so they all change together. |
| **LC Save Image 💾** | Saves images with workflow metadata, and CivitAI parameters when paired with LC Save Metadata. |
| **LC Save Metadata 🏷️** | Builds the metadata (models, AIR or URL, settings) that LC Save Image writes. |
| **LC Seed Jump 🌱** | Takes a seed and a jump value and outputs the seed plus five successive jumps. |
| **LC Sharpen Pro** | Undoes softness (deconvolution) with texture and clarity, halo control and skin protection (optional skin_mask from LC Skin Master). Presets for photos, line art, anime and illustration. |
| **LC Show Any 🔤** | Shows any value on the node and passes it through with its type unchanged. |
| **LC Show Text 🔤** | Shows a string on the node and passes it on. |
| **LC Sigma Curve** | Draw a custom sigma curve on the node, save it, and reuse it. |
| **LC Sigma Resample** | Resamples a sigma curve to a new step count while keeping its start and end sigma (also registered as LCChangeStepCount). |
| **LC Sigmas (BETA)** | One scheduler for one- and two-pass sampling: sigma curve presets (base, beta, flowmatch, hyperbolic, gaussian, your saved curves) you can bend by dragging the graph, step swap, denoise, continue or renoise on the second pass, and sigma shift. Takes regular and RES4LYF / ClownShark sampler names. |
| **LC Size Pad 📐** | A 2D slider for width x height: drag the frame's corner. Model presets (MiniMax H3, Krea 2, SDXL, LTX, Klein 9B, Wan 2.2) snap to the model's step and stop at its megapixel limit; aspect lock and portrait / landscape flip. |
| **LC Skin Beauty ✨** | Cools, brightens and evens skin in LAB with presets, protecting highlights, with an optional mask. Runs on GPU or CPU. |
| **LC Skin Master ✨ (BETA)** | The whole skin chain in one node on one face-aware skin map: grit, pores, blemishes, lines, freckles, eyes, skin tone and colour, each done once. Presets from a light clean-up to plastic-skin restore, weathered and sun-kissed. Outputs the skin mask for Sharpen Pro. |
| **LC Skin Texture ✨ (BETA)** | Adds real pore texture to skin that came out too smooth, from a real skin photo (only its fine relief, never its colour). Optional protect_mask leaves the detailers' areas alone. |
| **LC Skin Upscale** | Upscales only the masked skin area with a CNN model and blends it back. Optional protect_mask leaves the detailers' areas alone. |
| **LC Slider** | A slider on the node face that outputs an int or float. |
| **LC Speed Boost (BETA) 🚀** | About 2x faster sampling (about 1.4x on SDXL / Pony / Illustrious), same quality: the picture starts at half size and grows to full size partway through. Plug it into the high pass sampler. Does not work on MOSS Image. |
| **LC Speed Boost 🚀 KSampler (BETA)** | A KSampler with Speed Boost built in. Same inputs, plus start / end at step so it can chain into another sampler. Takes ClownShark (RES4LYF) samplers. |
| **LC Split Sigma Scheduler** | Splits sigmas between two models for a dual-model SamplerCustomAdvanced. |
| **LC Split Sigmas (Advanced)** | Splits sigma curves at a swap step into a high and a low set. |
| **LC Stop 🛑** | A queue breakpoint you can enable. The play button (or Run) carries on with the same seeds, so everything above the stop comes from the cache. |
| **LC Text Overlay** | Draws text on an image with a draggable position, font size and color. |
| **LC Text Remove 🔪** | Removes up to twenty substrings from a text, in order. |
| **LC Text Replace ✂️** | Runs up to twenty find and replace pairs (optionally regex) on a text. |
| **LC Timer ⏱️** | Times every run and scores the newest one against the 5 before it: faster in green, slower in red. Lists the last 10 runs. Stopped and fully cached runs are left out. |
| **LC Tone Match** | Keeps the reference's broad lighting and color while keeping the image's fine detail, with an optional mask. |
| **LC Vibrance** | Smart saturation (vibrance) with optional plain saturation and skin protection. |
| **LC Vignette** | Darkens or brightens the edges of the image. |
| **LC VRAM Cache Clear** | A pass-through node that clears GPU and model cache when it runs, also on its own branch with nothing after it. |
| **LC Watermark 💧** | Composites a watermark image you position by dragging, with live size and opacity. Transparent PNGs keep their transparency through watermark_mask. |
| **LC Weighted Prompt ⚖️** | A prompt box with a weight per word: click a word, move the slider (green above 1 with its number, red below, under 0 taken out). Type in the box or wire a prompt in and edit it there; block (on change, always, never) decides which one is used. Krea 2 (plain, Image Reference Edit, Identity Edit, ControlNet), MOSS Image, Anima and CLIP models. |
| **LC Widget To String** | Reads a widget on another node as a string. |
| **LC ✂️ Duplicate Tags 🏷️** | Removes repeated tags so none gets double weight (long_hair = (long hair:1.2)). Optional second prompt to merge two and clean them together. |
| **LC 🚦** | A light for a boolean: one color for true, one for false (or none). Colors behind the gear. |
| **Legend Effects 🪄** | In homage to Legendaer: VHS TV, Pixelation, Digital Glitch, Night Vision, Blueprint, Frosted Glass, Gameboy, Edge-Preserving Blur, Morphology and Quantize on one node. Pick a look and only its settings show; strength and the on-node wipe compare. |
| **Prompt** | A prompt text box (was LC Positive). The Vision Assistant swaps it in for other packs' text boxes, or LC Negative when the box feeds a negative. |
| **Prompt to Conditioning** | Encodes a text prompt into CLIP conditioning. |
| **🌱LC Seed** | A utility seed with a mode that also works when you queue only this node. |
| **🎨LC Color Palette** | Picks a 4 to 6 color palette from a preset or from an image, for use in prompts. |
| **🎲LC Wildcard** | Picks a random line from a wildcard text file. |
| **📐 LC Aspect Ratio Simplifier** | Resizes an image and/or mask to a target size and outputs image, mask, size, empty latent and batch. |
| **📐 LC Aspect Ratio Simplifier (pipe)** | Does the same as the Aspect Ratio Simplifier and adds a pipe output for Get/Set. |
| **📝 LC Save Text** | Writes a text string to a file in the output folder. |
| **🗒️LC Camera** | Sets camera framing and depth of field for a prompt from distance and angle presets. |
| **🗒️LC Lighting** | Sets lighting style and direction for a prompt from presets plus your own notes. |
| **🗒️LC Scene Builder** | Builds a scene description from scene presets and objects. |
| **🗒️LC Style Selector** | Picks a style preset (and quality level) for a prompt and adds your own notes. |
| **🗒️LC Subject** | Describes the subject of a prompt with freeform text plus pose, action, outfit and placement options. |
| **🗒️LC Subject Array** | Combines several subject outputs into one line. |
| **🧩LC Prompt Assembler** | Assembles the prompt builder pieces (subject, camera, lighting, style, scene) into one prompt or JSON. |

---

## LC AV v0.5.21

[github.com/lonecatone23/ComfyUI_LC_AV_nodes](https://github.com/lonecatone23/ComfyUI_LC_AV_nodes)

| Node | What it does |
|---|---|
| **LC Audio Channel 🎚️** | Splits stereo audio into left and right, and duplicates mono to both. |
| **LC Audio Crop ✂️** | Crops audio from a start time to an end time (MM:SS). |
| **LC Audio Duration ⏱️** | Outputs the audio length as seconds and minutes, as int and float. |
| **LC Audio EQ 3-Band 🎛️** | A 3-band equalizer with a low shelf, a peaking mid and a high shelf. |
| **LC Audio Separate 🎼** | Splits audio into Bass, Drums, Other and Vocals stems with Hybrid Demucs. |
| **LC Audio Volume 🔊** | Changes audio volume with a slider and soft-clips after the gain. |
| **LC AV Pipe (in/edit) 🎬** | Packs or edits an LC_AV_PIPE holding video, audio and settings. |
| **LC AV Pipe Out 🎬** | Unpacks an LC_AV_PIPE into its slots and passes the av_pipe on. |
| **LC Create Video 🎬** | Builds an LC_AV_PIPE from an image batch (it does not encode a file). |
| **LC Final Frame 🖼️** | Outputs the last frame of an image batch. |
| **LC Frame Interpolate 🎞️** | Smooth motion with RIFE 4.26: any frame rate, not just 2x, with a progress bar. Holds hard cuts and matches the video to its sound. |
| **LC Get Latent Size 📐** | Reads the pixel width and height of a latent, plus batch and frames for video latents. |
| **LC H3 Audio Sync (BETA) 🎤** | Makes an H3 video perform your own track (a song, a line of dialogue) instead of sound the model invents. |
| **LC H3 Make (BETA) 🎥** | Makes the shots of an LC H3 Story: wraps the people, pictures and sound around each shot's lines, samples it and saves it (takes, the tail the next shot starts from, the joined movie). |
| **LC H3 Save to Story (BETA) 🃏** | Puts a picture straight onto its Story card or a shot's start / end frame. Cast, outfit and prop pictures are cut out onto plain grey. |
| **LC H3 Shot Card (BETA) 🎞️** | Storyboard frames with any image model: one shot's start or end frame as a prompt, its blocking boxes, the background and the cast pictures. |
| **LC H3 Story (BETA) 🎬** | The whole movie on one node: cast, outfits, places, props and shots, each shot's lines to read and edit, and warnings before you render. The board redoes or repairs one shot and flags the ones a change broke. |
| **LC H3 Story Card Prompt (BETA) 📝** | Turns a Story cast, outfit, place or prop card into a prompt and an empty latent for any image model, so the card gets its picture. |
| **LC H3 Ultimate Upscale (BETA) 🔭** | The MMH3 Ultimate Upscale in one node for a normal MiniMax H3 workflow: H3 latent upscaler plus a light tiled H3 pass. |
| **LC H3 Upscale (BETA) 🔭** | Upscales one long-video segment per run from its saved latent, once the cut is final. |
| **LC Load Audio 📂** | Loads audio from the input folder with start and end trim and a preview player. |
| **LC Load Video 🎞️** | Loads a video exactly as it is: every frame at its own size, its sound and its frame rate. No resizing or frame skipping. |
| **LC Pipe → AV Pipe 🔌** | Converts an LC_PIPE or MiniMax H3 pipe into an LC_AV_PIPE, copying only the shared fields. |
| **LC Preview Video 📺** | Plays a video on the node, from a file or a batch of frames with its sound. Nothing is saved to your output folder. |
| **LC Save Video Metadata 🏷️** | Builds the same metadata as LC Save Metadata, for LC Save Image or LC Save Video. |
| **LC Save Video 💾** | Saves video with Video Combine style options (frame rate, loop, format, pingpong, crf, pix_fmt, audio). |
| **LC VAE Decode 🧩** | A VAE Decode with a switch between full and tiled decoding. |

---

## LC MaskMaker v0.29.8

[github.com/lonecatone23/ComfyUI_LC_MaskMaker_nodes](https://github.com/lonecatone23/ComfyUI_LC_MaskMaker_nodes)

| Node | What it does |
|---|---|
| **LC 360 View 🧭** | Flat camera views out of a 360 panorama: drag on the node to aim, list views as name: yaw, pitch, fov and get them all as one batch. One panorama gives every shot of a scene the same room. |
| **LC Auto Adjust 🔆** | One-click auto levels (per channel, luminance, saturation or mono) with trims, a strength blend and an optional mask. |
| **LC Character Detailer (BETA) 🩹** | LC Smart Detailer for one character: SAM 3 finds every match, then only the one you pick is redrawn (left to right, largest, or the one inside a box from LC Bounding Boxes). Give each character its own LoRA branch and detailer, so a character LoRA never bleeds onto the other faces. |
| **LC Character Detailer (pipe) (BETA) 🩹** | The same, with model, VAE and sampler settings from the LC pipe. A wired model overrides the pipe's. |
| **LC Create Mask 🖼️✏️** | Draws a mask right on the node with points or a freehand pencil, with feather, invert and opacity built in. |
| **LC Depth Anything V2 🌊** | Makes a Depth Anything V2 depth map (bright = near) as an image and a mask. Model list reads the same on every machine. |
| **LC Detail Finder (BETA) 🎯** | A detailer per character, step 1: SAM 3 finds every match once (every face). With face, hair each face gets its own hair. |
| **LC Detail Sorter (BETA) 🔢** | Step 2: puts the SAM 3 masks in order (left to right, right to left, top to bottom, largest first) and breaks them out as outputs 1 to 8, numbered on the preview. |
| **LC Detailer For Each (BETA) 🩹** | Step 3, one per character: redraws that person with their own LoRA branch, conditioned prompt and seed. Works on its own or on an LC pipe; anything plugged in beats the pipe. Same engine as LC Smart Detailer. |
| **LC Face Crop 📐** | Crops to a format with the faces placed well instead of a blind centre crop, using the Aspect Ratio Simplifier presets. Framing from widest to face only. |
| **LC Image Blend Advance 🎚️** | Places a layer on a background (position, scale, rotate, mirror) and blends it with 29 blend modes through an optional mask. |
| **LC Outpaint, Rotate, & Pad 🔄** | Turn, crop and pad a picture by dragging on the node, with a portrait / landscape flip. The mask covers the padding and the corners a turn opens up. max_megapixels stops the frame at that size. |
| **LC Krea2 AnyPaint 🩹** | Krea 2 inpaint and outpaint with the AnyPaint LoRA. Everything outside the mask comes back exactly as it was, and the seam disappears. |
| **LC Z-Image AnyPaint 🩹** | The same inpaint and outpaint for Z-Image (Turbo / Base), painted by the Z-Image Fun ControlNet Union 2.1 patch instead of a LoRA. Everything outside the mask comes back exactly as it was. |
| **LC SDXL AnyPaint 🩹** | The same inpaint and outpaint for any SDXL checkpoint (SDXL, Pony, Illustrious), painted by ControlNet Union ProMax, Fooocus inpaint optional. No LoRA needed. |
| **LC Flux 3 Klein AnyPaint 🩹** | The same inpaint and outpaint for Flux 3 Klein, painted in edit mode with AusBoss's Outpaint LoRA: the area is filled gray and the model fills it while your picture stays put. |
| **LC MOSS Box Edit 🖌️ (BETA)** | Draw boxes on a picture with LC Bounding Boxes and MOSS Image redraws only those boxes, seeing the whole picture while it works; everything outside stays pixel for pixel the same. Change clothes, add a character or a sign, or take something out. |
| **LC MOSS Control 🕹️** | ControlNet for MOSS Image: the picture follows a depth map (pose, shape) and / or a color region map, with an end point for each. Runs darask0's Color-Depth Control adapter. |
| **LC Mask Refine ✨** | Tightens a mask with a trimap, using a guided filter or VITMatte on the edge band only, with a before/after wipe. |
| **LC Normal Map (BAE) 🗺️** | Makes a BAE surface normal map (RGB = XYZ), the same style ControlNet's normal_bae makes. |
| **LC Outpaint 🖌️➕** | Drag the canvas edges outward on the node to build a grey canvas and a mask of the new area. max_megapixels stops the edges at that size. |
| **LC Person Mask 🧍** | Selects parts of a person (face, hair, body, clothes, accessories, background) with Segformer or MediaPipe. remove_features makes a skin-only mask. |
| **LC Relay VSR Upscale 🧩** | RelayVSR upscale in one node: model, VAE and sampler built in, downloaded on first use. 2x for video, 4x for pictures. source: video keeps the frames matched so they stay steady, image upscales each picture on its own. Keeps VRAM flat on 8 GB cards (a 5 s clip at 4x in about 104 s on an RTX 5060 laptop). Needs ComfyUI 0.44 or newer. |
| **LC Remove Background ✂️** | Removes the background with BiRefNet and outputs an RGBA cutout, the mask and the subject on a solid color. |
| **LC Segment Anything 🎯** | Selects things by describing them, using GroundingDINO + SAM or SAM 3, with optional edge refine. |
| **LC Smart Detailer 🩹** | Replaces the SEGS / Impact detailers. Finds what you type (hands, face, eyes) with SAM 3 and redraws each one in its own upscaled crop, then blends it back in. |
| **LC Smart Detailer (pipe) 🩹** | The same, with model, VAE and sampler settings from the LC pipe. A wired model or VAE overrides the pipe's. |
| **LC Touch Mask (BETA) 👆** | Mask one thing exactly: draw around it and SAM 3 finds its edges. Tap it to grow to the next bigger thing (face, face + hair, head, person), double-tap to step back. Ctrl + draw cuts out. Threshold, smooth and a fine edge finish built in. |
| **LC VOSR2 Upscale 🧩** | Fast, low-VRAM upscale with VOSR 2.0, built in: sharpens and adds fine detail without redrawing the picture. 1.5x to 4x in one pass, 6x and 8x in two. |
| **LC VOSR2 Upscale (pipe) 🧩** | The same on the LC pipe, after the pipe detailers. Carries the detailers' areas to the new size (protected output) for LC Skin Upscale / LC Skin Texture. |

---

## LC Vision v1.6.27

[github.com/lonecatone23/ComfyUI_LC_Vision_nodes](https://github.com/lonecatone23/ComfyUI_LC_Vision_nodes)

| Node | What it does |
|---|---|
| **LC Vision Showrunner (BETA) 🎬** | Plans a long MiniMax H3 video as CUT / CONTINUE segments, fixes each join to how the last segment really ended, and saves / loads the project file (shot list, references, settings). |
| **LC Vision Reviewer 🕵️ (BETA)** | Quality gate: yes/no checks on hands, faces, text, artifacts, prompt match and your own questions. Flags a bad render, or blocks everything after it. |
| **LC Vision Shot List (BETA) 📋** | The story for the Showrunner, filled in like a form: the place, the cast and one row per shot. Suggests the segment count and warns about lines too long for their shot. No AI involved. |
| **LC Vision Storyboard Builder (BETA) 🎞️** | Pictures for a Showrunner movie: finds what the project is missing (faces, places, anchors) and makes one prompt, latent and seed per picture for the sampler. |
| **LC Vision Storyboard Save (BETA) 🎞️** | Saves the Storyboard Builder's pictures into the project. 📂 Load on the Showrunner adds them to the Reference Assembler. |
| **LC Vision Storyboard Sheet (BETA) 🎞️** | The storyboard on the node: a card per picture. ✅ Use puts it in the Reference Assembler, ↻ makes it again, ✎ changes its prompt. Nothing to wire. |
| **LC Vision Redirect (BETA) 🔬** | Kept for older workflows: LC Vision Showrunner now fixes the joins itself. |
| **LC Vision Danbooru Caption 🏷️** | Prompts for SDXL, Pony and Illustrious from one image or a rough idea: a short or detailed caption, real Danbooru tags, or a sentence plus tags. Optional quality tags and a matching negative. |
| **LC Vision Caption 📝** | Generates text from a loaded LC Vision model, an instruction, up to three reference images and a reference video. |
| **LC Vision Loader 🔬** | Loads a Qwen-VL GGUF model and its vision projector. keep_model_loaded off unloads it after the Vision nodes are done, so the image model gets the whole card. |
| **LC Vision Moviemaker 🎥** | Plans a video as several continuous segments in one call, each written as a self-contained MiniMax H3 prompt. |
| **LC Vision Prompt Enhancer 📝** | Rewrites a prompt through an LC Vision model using a preset instruction (text only). Wire LC MOSS Layout Prompt into it and it enhances the scene and boxes, boxes kept. |

---

## LC ModelBuilder v0.7.4

[github.com/lonecatone23/ComfyUI_LC_ModelBuilder_nodes](https://github.com/lonecatone23/ComfyUI_LC_ModelBuilder_nodes)

| Node | What it does |
|---|---|
| **LC Anima Block Merge Advanced** | The Krea2 Block Merge Advanced for Anima: a curve over its 28 blocks plus sliders for the x embedder, timestep embedder and norm, LLM adapter and final layer. Presets. |
| **LC Anima LoRA Block Scan** | The Krea2 LoRA Block Scan for Anima, scoring anime faces with CCIP. |
| **LC Anima LoRA Editor** | The Krea2 LoRA Editor for Anima: same controls, Anima's 28 blocks and layer types. |
| **LC Anima LoRA Merge** | The Krea2 LoRA Merge for Anima: two to four Anima LoRAs with a per-block A / B curve. |
| **LC Checkpoint Save** | Saves an all-in-one checkpoint (model, clip, vae) with an enabled toggle to skip the save. metadata: keep all, or necessary only (no workflow or training details). |
| **LC Diffusion Model Save** | Saves just the diffusion model, with no clip or vae. Same metadata switch. |
| **LC Face Variety Scorer 🧑‍🤝‍🧑** | Scores how alike the faces in a batch are (0 to 1, lower = more variety), plus a crowd score for group shots. Photo (ArcFace) or anime (CCIP) mode. |
| **LC Fingerprint Identify 🔎** | What is this model made of? Its recipe from your fingerprint library, block by block: which models were merged and at what ratio, merged-in LoRAs with their strength, how sure it is of each, and a heatmap. It can only name what is in the library. |
| **LC Fingerprint Library 📚** | Goes through your folders and stores a small fingerprint (about 1 MB) of every model and LoRA, with its family. Once a file is in, the original can go. Reruns only add what is new. |
| **LC Krea2 Block Merge Advanced** | Merges Krea2 checkpoints with a draggable per-block ratio curve across the 28 blocks plus sliders for the named regions. |
| **LC Krea2 LoRA Block Scan** | Finds where a LoRA locks the face or changes the whole image by turning off one block group at a time, and suggests a block curve for the Editor. |
| **LC Krea2 LoRA Editor** | Loads a Krea 2 LoRA with each of the 28 blocks turned up or down, attention and MLP scaled separately, and spikes softened. |
| **LC Krea2 LoRA Merge** | Merges two to four Krea 2 LoRAs with a per-block A / B curve (sum or TIES). |
| **LC Krea2 Semantic Vector Tuner** | Amplifies or attenuates specific regions of a single Krea2 checkpoint's weights (not a merge). |
| **LC LoRA Bake 🍞** | Bakes up to 4 LoRAs into a model file and saves it as a new model, with an optional per-block curve. Reads every LoRA format ComfyUI reads and writes the recipe into the file. Runs on the CPU, no VRAM needed. |
| **LC LoRA Extract** | Turns a finetune into a LoRA (finetuned minus its base): all layers, blocks only or a custom block list. Unchanged layers are left out. |
| **LC LoRA Save** | Saves an edited or merged LoRA as a standard file with every edit baked in, optionally at a new rank, with enabled and embed_workflow switches. |
| **LC Model Fingerprint 🔍** | One model against a reference, layer by layer, from the weights themselves: the same model at another precision, built on it, a block merge (the chart shows which blocks) or not related. With a LoRA: whether it was merged in and at about what strength. |
| **LC Model Merge (any precision)** | Merges two models stored in different precisions (bf16 with fp8, int8, nvfp4 or GGUF, in either order). The result stays full precision. |
| **LC Model Quantize 🗜️** | Saves a smaller copy of a model: fp8, mxfp8, nvfp4, int8 or int4 (load with the stock loader) or GGUF Q8_0 to Q2_K. From the wired MODEL (LoRAs baked in) or straight from a file of any size. |
| **LC MOSS Block Merge Advanced** | Merges MOSS Image models with a draggable per-layer ratio curve across the 42 layers, plus sliders for the parts outside them (picture in, prompt in, timestep, modulation, final layer). Presets save and load. |
| **LC Scoreboard 🏆** | Head-to-head counter for A / B tests: #1 Win, Tie and #2 Win buttons, with the leader and percentages shown on the node. |
| **LC Strip Metadata 🧹** | Cleans the metadata out of a model you already saved (embedded workflow, training details, titles). The weights are copied byte for byte, never loaded, so it loads exactly as before. Writes a _clean copy or replaces the original. |
| **LC VAE Compare** | Decodes the same latents with up to six VAEs, side by side with a 1:1 detail crop, a sharpness number and how far each lands from the first. |
| **LC VAE Merge** | Merges the decoders of two VAEs of the same family, coarse shapes to fine texture. The encoder stays the base's, so the result still fits the models made for it. |
| **LC VAE Save** | Saves a VAE to models/vae in fp32, bf16 or fp16. |

---
"True Nothing is. Permitted Everything is"- Yoda Auditore, Assassin's Wars

## Source Node 4155

## LC Relay VSR Upscale 🧩

**What is it?**

- Relay VSR in one node. The model, VAE and sampler are built in.
- Use 2x or 4x for images 🖼️ 
- 2x or 4x for video 🎞️ (2x on smaller machines)
- A fraction of the time VOSR2 or SEEDVR2 takes, and higher quality.
- ✋ **The first run downloads the models:** 5.2 GB per model, plus a 128 MB VAE, into `models/diffusion_models` and `models/vae`. A toast tells you it started. Press Stop to cancel. Already have them? They are found wherever they are.

**Settings ⚙️**

- **source:**
    - **video:** the frames are matched to each other, so the video stays steady. Use it for anything that came from a video.
    - **image:** every picture is upscaled on its own, so nothing carries over between them. Use it for a batch of different pictures. One picture comes out the same either way.
- **upscale:** 2x or 4x. Each one is its own model.
- **detail:** 1.0 is the full model output. Lower moves toward a plain upscale.

**Video 🎞️**

- **source:** video
- **upscale:** 2x
- ✋ First run downloads the 2x model (5.2 GB).

### Sizes and times ⏱️

| Input | Length | 2x output | 2x time | 4x output | 4x time |
|---|---|---|---|---|---|
| 960 x 544 video | 3 s | 1920 x 1088 | 9 s | 3840 x 2176 | 21 s |
| 960 x 544 video | 5 s | 1920 x 1088 | 12 s | 3840 x 2176 | 34 s |
| 896 x 1152 video | 6.6 s | 1792 x 2304 | 22 - 24 s | 3584 x 4608 | 72 - 75 s |
| 1056 x 1320 picture | - | - | - | 4224 x 5280 | 6 s |
| **8 GB laptop:** 960 x 544 video | 5 s | 1920 x 1088 | 27 s | 3840 x 2176 | 118 s |

\* RTX 5090 unless noted, laptop is an RTX 5060 8 GB. 24 fps, models already downloaded, first-run download not included.
- 4x on the 8 GB laptop is under 2 minutes for 5 seconds of video (yes, it actually runs on a 🥔)

- 960x544 clip, 124 frames at 24 fps. Model already loaded.
- 💡 VRAM stays flat on 8 GB cards, so long clips do not slow to a crawl.

### Manual download 📂 (optional)

- The node downloads these on first use. Grab them yourself if you'd rather not wait mid-run.


- [Relay 2x model](https://huggingface.co/Comfy-Org/RelayVSR/resolve/main/diffusion_models/relayvsr_x2_lightx2v_int8_convrot.safetensors?download=true)

- [Relay 2x VAE](https://huggingface.co/Comfy-Org/RelayVSR/resolve/main/vae/relayvsr_flash_vae_x2_fp32.safetensors?download=true)

- [Relay 4x model](https://huggingface.co/Comfy-Org/RelayVSR/resolve/main/diffusion_models/relayvsr_x4_int8_convrot.safetensors?download=true)

- [Relay 4x VAE](https://huggingface.co/Comfy-Org/RelayVSR/resolve/main/vae/relayvsr_flash_vae_x4_fp32.safetensors?download=true)



```
ComfyUI/
└── models/
    ├── diffusion_models/
    │   ├── relayvsr_x2_lightx2v_int8_convrot (5.2 GB)
    │   └── relayvsr_x4_int8_convrot(5.2 GB)
    └── vae/
        ├── relayvsr_flash_vae_x2_fp32
        └── relayvsr_flash_vae_x4_fp32
```


## Source Node 4161

**💡You might want to change this between pro post and relay.**
- I am not 100% sold on having relay where it is, and not before the skin detailer, but I have not been able to bench it yet

⚠️ Do not forget to switch it in the Save 💾 area as well
