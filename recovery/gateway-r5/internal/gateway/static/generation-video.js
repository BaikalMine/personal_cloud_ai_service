(function bootstrapGenerationVideo(root, factory) {
  const api = factory();
  if (typeof module === "object" && module.exports) module.exports = api;
  if (!root) return;
  root.AIGatewayGeneration = root.AIGatewayGeneration || {};
  root.AIGatewayGeneration.video = api;
})(typeof window !== "undefined" ? window : null, function generationVideoFactory() {
  const MODE_FRAMES = "frames";
  const MODE_REFERENCES = "references";
  const aspectPresets = {
    "1:1": [1080, 1080],
    "4:5": [1080, 1350],
    "16:9": [1344, 768],
    "9:16": [1080, 1920],
    "4:1": [1600, 400],
    "2:3": [832, 1248],
    "3:2": [1248, 832],
    "3:4": [896, 1152],
    "4:3": [1152, 896],
    "21:9": [1536, 640],
  };

  const normalizeMode = (mode) => mode === MODE_REFERENCES ? MODE_REFERENCES : MODE_FRAMES;
  const createState = (overrides = {}) => ({ mode: MODE_FRAMES, profileID: "regular", ...overrides });
  const reduce = (state = createState(), action = {}) => {
    switch (action.type) {
      case "SET_MODE":
        return { ...state, mode: normalizeMode(action.mode) };
      case "SET_PROFILE":
        return { ...state, profileID: String(action.profileID || "regular") };
      default:
        return state;
    }
  };

  const activeImageLimit = ({ isMiniMax = false, mode = MODE_FRAMES, maxInputImages = 1 } = {}) => {
    const maximum = Math.max(1, Number(maxInputImages) || 1);
    return isMiniMax && normalizeMode(mode) === MODE_FRAMES ? Math.min(2, maximum) : maximum;
  };

  const referencesAvailable = ({ isMiniMax = false, mode = MODE_FRAMES } = {}) => Boolean(
    isMiniMax && normalizeMode(mode) === MODE_REFERENCES,
  );

  const profileID = ({ integratedTurbo = false, turbo = false } = {}) => (
    integratedTurbo ? "integrated_turbo" : turbo ? "turbo" : "regular"
  );

  const findProfile = (manifest, id) => manifest?.quality_profiles?.find((profile) => profile.id === id) || null;

  const dimensionsForAspect = ({ sourceSize = null, aspect = "9:16", swap = false } = {}) => {
    const dimensions = sourceSize?.width && sourceSize?.height
      ? [Number(sourceSize.width), Number(sourceSize.height)]
      : [...(aspectPresets[aspect] || aspectPresets["9:16"])];
    return swap ? [dimensions[1], dimensions[0]] : dimensions;
  };

  const isBFSCompactProfile = sizing => sizing === "bfs_native" || sizing === "bfs_planner";

  const bfsCompactResolution = (reference, quality, sizing) => {
    const sourceWidth = Number(reference?.width), sourceHeight = Number(reference?.height);
    if (!(sourceWidth >= 32 && sourceHeight >= 32)) return null;
    const roundEven = value => value % 1 === 0.5 ? 2 * Math.round((value - 0.5) / 2) : Math.round(value);
    let width, height;
    if (sizing === "bfs_native") {
      const scale = Math.min(1, 576 / Math.max(sourceWidth, sourceHeight));
      [width, height] = [roundEven(sourceWidth * scale), roundEven(sourceHeight * scale)];
    } else {
      const ratio = sourceWidth / sourceHeight;
      [width, height] = [32 * roundEven(Math.sqrt(300000 * ratio) / 32), 32 * roundEven(Math.sqrt(300000 / ratio) / 32)];
      if (width > sourceWidth || height > sourceHeight) [width, height] = [sourceWidth, sourceHeight];
    }
    const short = Math.min(width, height), ceiling = quality - quality % 32;
    if (short > ceiling) [width, height] = [Math.floor(width * ceiling / short), Math.floor(height * ceiling / short)];
    [width, height] = [width - width % 32, height - height % 32];
    return Math.min(width, height) < 32 ? null : { width, height, sourceWidth, sourceHeight };
  };

  const scaledResolution = ({ sourceSize = null, aspect = "9:16", swap = false, maxResolution = 480, multiple = 32, carousel = false, sizing = "current", referenceLimit = null } = {}) => {
    if (isBFSCompactProfile(sizing)) return bfsCompactResolution(referenceLimit, Number(maxResolution) || 720, sizing);
    const capLongSide = carousel || sizing === "long_side";
    let [sourceWidth, sourceHeight] = dimensionsForAspect({ sourceSize, aspect, swap });
    if (!capLongSide && !(sourceSize?.width && sourceSize?.height)) {
      const [width, height] = (Object.hasOwn(aspectPresets, aspect) ? aspect : "9:16").split(":").map(Number);
      [sourceWidth, sourceHeight] = swap ? [height, width] : [width, height];
    }
    const quality = Math.max(multiple, Number(maxResolution) || 480);
    const alignDown = value => Math.max(multiple, Math.floor(value / multiple) * multiple);
    const longSide = Math.max(sourceWidth, sourceHeight), shortSide = Math.min(sourceWidth, sourceHeight);
    let width, height;
    if (capLongSide) {
      const scale = Math.min(1, quality / longSide);
      width = alignDown(Math.round(sourceWidth * scale));
      height = alignDown(Math.round(sourceHeight * scale));
    } else {
      const short = sizing === "classic" && quality === 1080 && multiple === 32 ? 1088 : alignDown(quality);
      const long = longSide === shortSide ? short : Math.max(short, Math.round(quality * longSide / shortSide / multiple) * multiple);
      [width, height] = sourceWidth > sourceHeight ? [long, short] : [short, long];
    }
    const fit = Math.min(1, 4096 / Math.max(width, height), Math.sqrt(4_700_000 / (width * height)));
    if (fit < 1) [width, height] = [alignDown(width * fit), alignDown(height * fit)];
    if (referenceLimit) {
      const sourceW = Number(referenceLimit.width), sourceH = Number(referenceLimit.height);
      if (!(sourceW >= multiple && sourceH >= multiple)) return null;
      if (width > sourceW || height > sourceH) {
        if (!swap && referenceLimit.preserveAspect) [width, height] = [sourceW, sourceH];
        else if (sourceW * height <= sourceH * width) [width, height] = [sourceW, Math.floor(height * sourceW / width)];
        else [width, height] = [Math.floor(width * sourceH / height), sourceH];
        if (width < multiple || height < multiple) return null;
        [width, height] = [alignDown(width), alignDown(height)];
      }
    }
    return { width, height, sourceWidth, sourceHeight };
  };

  const longTimeline = (prompt, count) => {
    const matches = [...String(prompt || "").matchAll(/\[Shot\s+(\d+)\](?:[ \t]+At[ \t]+(\d{2}):(\d{2})\.(\d{3}))?[ \t]*,?/gi)];
    return Array.from({ length: Math.min(20, Math.max(2, Math.trunc(Number(count) || 2))) }, (_, index) => {
      const match = matches[index];
      const start = index * 15;
      const timestamp = match?.[2] !== undefined ? Number(match[2]) * 60 + Number(match[3]) + Number(match[4]) / 1000 : index === 0 ? 0 : -1;
      const text = match ? String(prompt).slice(match.index + match[0].length, matches[index + 1]?.index)
        .split(/\n\s*(?:overall_soundscape|non_diegetic_music)\s*:/i)[0].trim() : "";
      return { number: index + 1, start, end: start + 15, text,
        valid: matches.length === Number(count) && Number(match?.[1]) === index + 1 && timestamp === start && Number(match?.[3] || 0) < 60 && Boolean(text) };
    });
  };

  const editLongPart = (prompt, count, number, text) => {
    const source = String(prompt || "");
    const first = /\[Shot\s+\d+\]/i.exec(source);
    const sound = /\n\s*(?:overall_soundscape|non_diegetic_music)\s*:/i.exec(source.slice(first?.index ?? 0));
    const tailStart = sound ? (first?.index ?? 0) + sound.index : source.length;
    const prefix = source.slice(0, first?.index ?? tailStart).trimEnd();
    const tail = source.slice(tailStart);
    const shots = longTimeline(source, count).map(part => {
      const seconds = part.start;
      const marker = part.number === 1 ? "[Shot 1]" : `[Shot ${part.number}] At ${String(Math.floor(seconds / 60)).padStart(2, "0")}:${String(seconds % 60).padStart(2, "0")}.000,`;
      return `${marker} ${part.number === number ? text.trim() : part.text}`;
    });
    return `${prefix}\n${shots.join("\n")}${tail}`.trim();
  };

  return {
    MODE_FRAMES,
    MODE_REFERENCES,
    aspectPresets,
    createState,
    reduce,
    normalizeMode,
    activeImageLimit,
    referencesAvailable,
    profileID,
    findProfile,
    dimensionsForAspect,
    isBFSCompactProfile,
    scaledResolution,
    longTimeline,
    editLongPart,
  };
});
