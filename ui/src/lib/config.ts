// Labels and hints for the generated configuration forms.

const WORDS: Record<string, string> = {
  secs: '(seconds)', ms: '(ms)', gpio: 'GPIO', gps: 'GPS', mqtt: 'MQTT', ntp: 'NTP', rsyslog: 'rsyslog', tls: 'TLS', json: 'JSON',
  ipv4: 'IPv4', ip: 'IP', dns: 'DNS', ssid: 'SSID', psk: 'PSK', wifi: 'WiFi', eth: 'Ethernet', tz: 'Time zone', def: 'definition',
  oled: 'OLED', tx: 'TX', rx: 'RX', lora: 'LoRa', sds: 'super deep sleep', ls: 'light sleep', adc: 'ADC', ina: 'INA', pkc: 'PKC',
  rtttl: 'RTTTL', ptt: 'PTT', i2s: 'I²S', ws: 'WS', sd: 'SD', din: 'DIN', sck: 'SCK', led: 'LED', pwm: 'PWM', id: 'ID', utf8: 'UTF-8',
  bw: 'bandwidth', pa: 'PA', fem: 'FEM', lna: 'LNA', hal: 'HAL', gps_en: 'GPS enable', tak: 'TAK', nmea: 'NMEA', uart: 'UART', mac: 'MAC', ntp_server: 'NTP server', hop: 'hop', sx126x: 'SX126x', rf95: 'RF95', paxcounter: 'Paxcounter', iaq: 'IAQ', pm: 'PM', ble: 'BLE', ok: 'OK', url: 'URL',
}

export function fieldLabel(name: string): string {
  const words = name.split('_').map((w, i) => {
    const lw = w.toLowerCase()
    if (WORDS[lw]) return WORDS[lw]
    return i === 0 ? lw.charAt(0).toUpperCase() + lw.slice(1) : lw
  })
  return words.join(' ').replace(/^./, (c) => c.toUpperCase())
}

export function enumLabel(v: string): string {
  // Codes with digits (regions, hardware) read best as they are: EU_868 → EU 868.
  if (/\d/.test(v)) return v.replaceAll('_', ' ')
  return v.replaceAll('_', ' ').toLowerCase().replace(/^./, (c) => c.toUpperCase())
}

export const SECTION_LABELS: Record<string, string> = {
  device: 'Device', position: 'Position', power: 'Power', network: 'Network', display: 'Display', lora: 'LoRa', bluetooth: 'Bluetooth',
  security: 'Security', mqtt: 'MQTT', serial: 'Serial', external_notification: 'External notification', store_forward: 'Store & forward',
  range_test: 'Range test', telemetry: 'Telemetry', canned_message: 'Canned messages', audio: 'Audio', remote_hardware: 'Remote hardware',
  neighbor_info: 'Neighbor info', ambient_lighting: 'Ambient lighting', detection_sensor: 'Detection sensor', paxcounter: 'Paxcounter',
  statusmessage: 'Status message', traffic_management: 'Traffic management',
}
export const sectionLabel = (k: string) => SECTION_LABELS[k] ?? fieldLabel(k)

const HINTS: Record<string, string> = {
  'device.role': 'How the node treats rebroadcasting and visibility. Client fits most nodes; Router only for well-placed infrastructure.',
  'device.rebroadcast_mode': 'Which packets this node repeats.',
  'device.node_info_broadcast_secs': 'How often the node announces its name and key.',
  'lora.region': 'Must match your country. Transmitting is disabled until a region is set.',
  'lora.modem_preset': 'Every node on a mesh must use the same preset.',
  'lora.hop_limit': 'How many times your packets may be repeated (1–7, 3 is usual).',
  'lora.tx_enabled': 'Turn off to listen only.',
  'lora.tx_power': 'In dBm; 0 means the region\'s legal maximum.',
  'lora.channel_num': 'Frequency slot; 0 derives it from the primary channel name.',
  'lora.ignore_mqtt': 'Ignore packets that came in through MQTT.',
  'lora.override_duty_cycle': 'Ignore the region\'s duty cycle limit. Only if you are allowed to.',
  'position.fixed_position': 'Use the fixed position set below instead of GPS.',
  'position.position_broadcast_secs': 'How often to send position when smart broadcast is off.',
  'network.wifi_enabled': 'Turning WiFi off disconnects MeshDeck from this node.',
  'network.eth_enabled': 'Turning Ethernet off disconnects MeshDeck if that is how it connects.',
  'bluetooth.enabled': 'On ESP32 boards WiFi and Bluetooth cannot run at the same time.',
  'security.admin_channel_enabled': 'Allow the deprecated admin channel for remote administration.',
  'security.is_managed': 'Locks the device so only remote admins can change it.',
  'security.serial_enabled': 'Serial console and API.',
  'mqtt.proxy_to_client_enabled': 'Let the connected app (phone) carry MQTT instead of the node\'s own WiFi.',
  'telemetry.device_update_interval': 'How often the node broadcasts battery and channel use.',
}
export const fieldHint = (section: string, name: string) => HINTS[`${section}.${name}`]

/** Changes that make the firmware reboot after saving. */
export const REBOOTS = new Set(['lora', 'network', 'bluetooth', 'device', 'display', 'power', 'position', 'security', 'mqtt', 'serial'])
