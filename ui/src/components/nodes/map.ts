// A Leaflet map with the server's tile layer, styled for the GUI's themes.
import L from 'leaflet'
import 'leaflet/dist/leaflet.css'
import '@/components/nodes/map.css'


export function baseMap(el: HTMLElement, center: L.LatLngExpression, zoom: number): L.Map {
  const map = L.map(el, { zoomControl: true, attributionControl: true, worldCopyJump: true }).setView(center, zoom)
  // web.map_tile_url on the server; the public OSM tiles when it isn't set
  // OpenStreetMap's standard tiles; the dark theme recolours them in map.css.
  L.tileLayer('https://tile.openstreetmap.org/{z}/{x}/{y}.png', {
    maxZoom: 19,
    attribution: '&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a> contributors',
  }).addTo(map)
  map.attributionControl.setPrefix('<a href="https://leafletjs.com">Leaflet</a>')
  return map
}
