"""Build offline public road layers from a Geofabrik Bolivia PBF. No device data."""

import argparse
import gzip
import json
from pathlib import Path

import osmium

# West, south, east, north. These are reference coverage areas, independent
# of user locations. El Alto shares a continuous urban area with La Paz.
CITIES = {
    "la-paz-el-alto": (-68.31, -16.65, -67.96, -16.38),
    "cochabamba": (-66.35, -17.51, -66.02, -17.28),
    "santa-cruz": (-63.33, -17.95, -63.02, -17.63),
    "sucre": (-65.34, -19.11, -65.18, -18.96),
    "oruro": (-67.18, -18.05, -67.02, -17.88),
    "potosi": (-65.82, -19.65, -65.68, -19.5),
    "tarija": (-64.82, -21.63, -64.63, -21.45),
    "trinidad": (-64.98, -14.92, -64.82, -14.74),
    "cobija": (-68.85, -11.11, -68.70, -10.97),
}
STREETS = {"residential", "unclassified", "living_street", "pedestrian", "road", "service"}
MAIN = {"motorway", "trunk", "primary", "secondary"}


def style(tags):
    road = tags.get("highway", "").removesuffix("_link")
    if road in MAIN:
        return 3
    if road == "tertiary":
        return 2
    if road in STREETS and tags.get("access") != "private":
        return 1
    if tags.get("waterway") in ("river", "canal", "stream"):
        return 0
    return None


def build(source, target):
    target.mkdir(parents=True, exist_ok=True)
    layers = {key: [] for key in CITIES}
    processor = osmium.FileProcessor(str(source)).with_locations("sparse_mem_array")
    processor = processor.with_filter(osmium.filter.EntityFilter(osmium.osm.WAY))
    for way in processor:
        kind = style(way.tags)
        if kind is None or len(way.nodes) < 2:
            continue
        entry = way.nodes[0].location
        if not entry.valid():
            continue
        x, y = entry.lon, entry.lat
        for slug, (west, south, east, north) in CITIES.items():
            if west <= x <= east and south <= y <= north:
                points = [[round(node.lon, 5), round(node.lat, 5)]
                          for node in way.nodes if node.location.valid()]
                if len(points) >= 2:
                    # Retain only public line geometry, class and street name.
                    layers[slug].append([kind, way.tags.get("name", "")[:90], points])
                break
    manifest = []
    for slug, rows in layers.items():
        if not rows:
            continue
        data = json.dumps(rows, separators=(",", ":"), ensure_ascii=False).encode("utf8")
        compressed = gzip.compress(data, compresslevel=6, mtime=0)
        (target / (slug + ".bin")).write_bytes(compressed)
        manifest.append({"slug": slug, "bounds": CITIES[slug]})
        print(slug, len(rows), "lines,", len(compressed), "bytes")
    if not manifest:
        raise ValueError("No road geometry in the configured coverage areas")
    (target / "index.json").write_text(json.dumps(manifest, indent=2) + "\n", encoding="utf8")


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("pbf", type=Path)
    cli.add_argument("--target", type=Path, default=Path("public/atlas"))
    args = cli.parse_args()
    build(args.pbf, args.target)
