"use client";

import { GridLayer, control, type Coords } from "leaflet";
import "leaflet/dist/leaflet.css";
import { useEffect } from "react";
import { Circle, CircleMarker, MapContainer, Tooltip, useMap, ZoomControl } from "react-leaflet";
import type { Geofence, LocationPoint } from "@/lib/api";
import { attachAtlas, type AtlasState } from "./atlas";

// Compute the reference grid in the browser. Tile requests would disclose
// the area being viewed even if the coordinates were never sent as JSON.
function ReferenceGrid({ onLayer }: { onLayer: (layer: AtlasState) => void }) {
  const map = useMap();
  useEffect(() => {
    class Grid extends GridLayer {
      createTile(coords: Coords) {
        const corner = map.unproject([coords.x * 256, coords.y * 256], coords.z);
        const cell = document.createElement("div");
        cell.className = "location-cell";
        cell.setAttribute("aria-hidden", "true");
        cell.textContent = corner.lat.toFixed(4) + "°  " + corner.lng.toFixed(4) + "°";
        return cell;
      }
    }
    const grid = new Grid({ noWrap: true }).addTo(map);
    const release = attachAtlas(map, onLayer);
    const scale = control.scale({ imperial: false }).addTo(map);
    const resize = new ResizeObserver(() => map.invalidateSize({ pan: false }));
    resize.observe(map.getContainer());
    return () => {
      resize.disconnect();
      release();
      scale.remove();
      grid.remove();
    };
  }, [map, onLayer]);
  return null;
}

type Props = {
  point: LocationPoint; items: LocationPoint[]; onSelect: (id: string) => void;
  onLayer: (layer: AtlasState) => void; fences: Geofence[]; radius: number | null;
};

function Center({ point, zoom }: { point: LocationPoint; zoom: number }) {
  const map = useMap();
  useEffect(() => {
    map.setView([point.latitude, point.longitude], zoom, { animate: false });
  }, [point.event_id, point.latitude, point.longitude, zoom, map]);
  return null;
}

export default function LocationChart({ point, items, onSelect, onLayer, fences, radius }: Props) {
  const position: [number, number] = [point.latitude, point.longitude];
  const nearby = fences.filter((zone) => Math.abs(zone.latitude - point.latitude) < .004 &&
    Math.abs(zone.longitude - point.longitude) < .004);
  const extent = radius ?? Math.max(65, ...nearby.map((zone) => zone.radius));
  const zoom = Math.min(19, Math.max(3, Math.floor(Math.log2(
    156543 * Math.cos(point.latitude * Math.PI / 180) * 90 / Math.max(point.accuracy_m, extent)
  ))));
  return (
    <MapContainer center={position} zoom={zoom} className="location-chart" minZoom={2}
      maxZoom={20} attributionControl={false} zoomControl={false} scrollWheelZoom={false}
      zoomAnimation={false} fadeAnimation={false} markerZoomAnimation={false}>
      <ReferenceGrid onLayer={onLayer} />
      <Center point={point} zoom={zoom} />
      <ZoomControl zoomInTitle="Acercar" zoomOutTitle="Alejar" />
      {fences.map((zone) => (
        <Circle key={zone.id} center={[zone.latitude, zone.longitude]} radius={zone.radius}
          pathOptions={{ color: "#203b35", weight: 2, dashArray: "8 5", fillOpacity: 0.07 }}>
          <Tooltip>{zone.name} · {zone.radius} m</Tooltip>
        </Circle>
      ))}
      {radius !== null && <Circle center={position} radius={radius} interactive={false}
        pathOptions={{ color: "#9f382b", weight: 2, dashArray: "6 4", fillOpacity: .09 }} />}
      <Circle center={position} radius={point.accuracy_m} interactive={false}
        pathOptions={{ color: "#447d88", weight: 1.5, fillOpacity: 0.16 }} />
      {items.filter((item) => item !== point && Math.abs(item.latitude) <= 85.05112878).map((item) => (
        <CircleMarker key={item.event_id} center={[item.latitude, item.longitude]} radius={6}
          eventHandlers={{ click: () => onSelect(item.event_id) }}
          pathOptions={{ color: "#faf5e9", weight: 2, fillColor: "#203b35", fillOpacity: 1 }} />
      ))}
      <CircleMarker className="selected-location" pane="markerPane" center={position} radius={9} interactive={false}
        pathOptions={{ color: "#142a26", fillColor: "#e1b84b", fillOpacity: 1, weight: 3 }} />
    </MapContainer>
  );
}
