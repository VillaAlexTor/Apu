import geojsonvt from "geojson-vt";

// This worker receives tile numbers for the viewport. Only fixed, same-origin
// public layers are fetched. No request includes a tile, a person or a device.
type Area = { slug: string; bounds: [number, number, number, number] };
type Line = [number, string, [number, number][]];
type TileRequest = { id: number; x: number; y: number; z: number };

let index: ReturnType<typeof geojsonvt> | undefined;
let currentSlug: string | undefined;
let version = 0;
const coverage = fetch("/atlas/index.json", { credentials: "omit", redirect: "error" })
  .then(async (response) => response.ok ? await response.json() as Area[] : [])
  .catch(() => [] as Area[]);

async function select(lat: number, lng: number) {
  const revision = ++version;
  const area = (await coverage).find(({ bounds: [west, south, east, north] }) =>
    lng >= west && lng <= east && lat >= south && lat <= north);
  if (revision !== version) return;
  if (!area || !/^[a-z-]+$/.test(area.slug)) {
    index = undefined;
    currentSlug = undefined;
    postMessage({ state: "grid" });
    return;
  }
  if (index && area.slug === currentSlug) {
    postMessage({ state: "streets" });
    return;
  }
  index = undefined;
  currentSlug = undefined;
  try {
    const response = await fetch("/atlas/" + area.slug + ".bin", { credentials: "omit", redirect: "error" });
    if (!response.ok || !response.body) throw Error();
    const data = await new Response(response.body.pipeThrough(new DecompressionStream("gzip"))).json() as Line[];
    if (revision !== version) return;
    const collection = {
      type: "FeatureCollection" as const,
      features: data.map(([kind, name, coordinates]) => ({
        type: "Feature" as const, properties: { kind, name }, geometry: { type: "LineString" as const, coordinates },
      })),
    };
    index = geojsonvt(collection, { maxZoom: 20, indexMaxZoom: 12, indexMaxPoints: 12000, extent: 4096, buffer: 128 });
    currentSlug = area.slug;
    postMessage({ state: "streets" });
  } catch {
    if (revision === version) postMessage({ state: "grid" });
  }
}

self.onmessage = ({ data }: MessageEvent<TileRequest | { lat: number; lng: number }>) => {
  if ("lat" in data) {
    void select(data.lat, data.lng);
    return;
  }
  const { id, x, y, z } = data;
  const features = z < 10 ? [] : index?.getTile(z, x, y)?.features ?? [];
  postMessage({ id, features });
};
