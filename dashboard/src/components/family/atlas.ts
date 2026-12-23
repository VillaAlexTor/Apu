import { GridLayer, type Coords, type Map as LeafletMap } from "leaflet";

export type AtlasState = "loading" | "grid" | "streets";
type Line = [number, number][];
type Road = { tags: { kind: number; name: string }; geometry: Line[] };
type Label = { x: number; y: number; angle: number; name: string; size: number };

function segmentLabel(line: Line, name: string, size: number): Label | undefined {
  let best: Label | undefined;
  let longest = size * 0.7;
  for (let i = 1; i < line.length; i++) {
    const [ax, ay] = line[i - 1];
    const [bx, by] = line[i];
    const x = (ax + bx) / 32;
    const y = (ay + by) / 32;
    const length = Math.hypot(bx - ax, by - ay) / 16;
    if (length <= longest) continue;
    const angle = Math.atan2(by - ay, bx - ax);
    const width = size * Math.abs(Math.cos(angle)) / 2 + 10;
    const height = size * Math.abs(Math.sin(angle)) / 2 + 10;
    if (x < width || x > 256 - width || y < height || y > 256 - height) continue;
    longest = length;
    best = { x, y, angle: Math.abs(angle) > Math.PI / 2 ? angle + Math.PI : angle, name, size };
  }
  return best;
}

function render(tile: HTMLCanvasElement, roads: Road[], zoom: number) {
  const ctx = tile.getContext("2d");
  if (!ctx) return;
  ctx.scale(tile.width / 256, tile.width / 256);
  ctx.fillStyle = "#f3ebd8";
  ctx.fillRect(0, 0, 256, 256);
  ctx.lineCap = "round";
  ctx.lineJoin = "round";
  ctx.font = "600 11px Arial, sans-serif";
  const widths = [2.5, 4.5, 7, 10];
  const scale = Math.min(2.2, Math.max(.16, 2 ** ((zoom - 16) / 2)));
  const layers = widths.map(() => new Path2D());
  const labels: Label[] = [];
  for (const { tags: { kind, name }, geometry } of roads) {
    if (kind === 1 && zoom < 14 || kind === 2 && zoom < 12) continue;
    const path = layers[kind];
    for (const line of geometry) {
      if (line.length < 2) continue;
      path.moveTo(line[0][0] / 16, line[0][1] / 16);
      for (let i = 1; i < line.length; i++) path.lineTo(line[i][0] / 16, line[i][1] / 16);
      if (!name || zoom < (kind === 1 ? 16 : 13)) continue;
      const label = segmentLabel(line, name, ctx.measureText(name).width);
      if (label) labels.push(label);
    }
  }
  layers.forEach((path, kind) => {
    ctx.strokeStyle = kind === 0 ? "#8eb6bb" : "#c9c3af";
    ctx.lineWidth = widths[kind] * scale + 1.5;
    ctx.stroke(path);
    ctx.lineWidth = widths[kind] * scale;
    ctx.strokeStyle = ["#8eb6bb", "#fffdf6", "#fffcf0", "#e9c778"][kind];
    ctx.stroke(path);
  });
  ctx.textAlign = "center";
  ctx.textBaseline = "middle";
  ctx.strokeStyle = "#fffdf6";
  ctx.fillStyle = "#273c36";
  ctx.lineWidth = 3;
  const placed: Label[] = [];
  for (const label of labels) {
    const { name, angle, x, y, size } = label;
    if (placed.some((other) => other.name === name ||
      Math.hypot(x - other.x, y - other.y) < (size + other.size) / 2 + 10)) continue;
    placed.push(label);
    ctx.save();
    ctx.translate(x, y);
    ctx.rotate(angle);
    ctx.strokeText(name, 0, 0);
    ctx.fillText(name, 0, 0);
    ctx.restore();
  }
}

export function attachAtlas(map: LeafletMap, change: (value: AtlasState) => void) {
  const worker = new Worker(new URL("./atlas.worker.ts", import.meta.url));
  let key = 0;
  const tiles = new Map<number, { element: HTMLCanvasElement; zoom: number }>();
  class Streets extends GridLayer {
    createTile(coords: Coords) {
      const element = document.createElement("canvas");
      element.width = element.height = window.devicePixelRatio > 1 ? 512 : 256;
      element.setAttribute("aria-hidden", "true");
      const id = ++key;
      element.dataset.tile = String(id);
      tiles.set(id, { element, zoom: coords.z });
      worker.postMessage({ id, x: coords.x, y: coords.y, z: coords.z });
      return element;
    }
  }
  const layer = new Streets({ noWrap: true, minZoom: 10, zIndex: 2 });
  layer.on("tileunload", ({ tile }) => tiles.delete(Number(tile.dataset.tile)));
  worker.onmessage = ({ data }) => {
    if (data.state === "grid" || data.state === "streets") {
      if (data.state === "grid") layer.remove();
      else if (!map.hasLayer(layer)) layer.addTo(map);
      change(data.state);
      return;
    }
    const tile = tiles.get(data.id);
    if (tile && data.features.length) render(tile.element, data.features, tile.zoom);
    tiles.delete(data.id);
  };
  worker.onerror = () => { layer.remove(); change("grid"); };
  const select = () => {
    const center = map.getCenter();
    worker.postMessage({ lat: center.lat, lng: center.lng });
  };
  map.on("moveend", select);
  select();
  return () => {
    map.off("moveend", select);
    worker.terminate();
    tiles.clear();
    layer.remove();
  };
}
