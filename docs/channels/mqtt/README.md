# 📡 MQTT Channel

Limulus supports any MQTT client as a chat channel. Devices or services publish requests to a broker; Limulus subscribes, processes them, and publishes responses back.

## 🚀 Quick Start

**1. Add the channel to `~/.limulus/config.json`:**

```json
{
  "channel_list": {
    "mqtt": {
      "enabled": true,
      "type": "mqtt",
      "settings": {
        "broker": "tcp://localhost:1883",
        "agent_id": "assistant"
      }
    }
  }
}
```

**2. Start the gateway:**

```bash
limulus gateway
```

**3. Send a message from any MQTT client:**

```bash
mosquitto_pub -t "/limulus/assistant/device1/request" \
  -m '{"text": "What is the CPU usage?"}'
```

**4. Subscribe to receive the response:**

```bash
mosquitto_sub -t "/limulus/assistant/device1/response"
```

---

## 📨 Topic Structure

```
{prefix}/{agent_id}/{client_id}/request    # Client → Limulus
{prefix}/{agent_id}/{client_id}/response   # Limulus → Client
```

| Segment | Description |
|---------|-------------|
| `prefix` | Topic prefix, configured server-side. Default: `/limulus` |
| `agent_id` | Limulus instance identifier, set in `agent_id` config field |
| `client_id` | Client-defined session identifier — use a stable ID per device to maintain conversation context |

### Message Payload (JSON)

```json
{ "text": "your message here" }
```

---

## ⚙️ Configuration

### config.json

```json
{
  "channel_list": {
    "mqtt": {
      "enabled": true,
      "type": "mqtt",
      "settings": {
        "broker": "ssl://your-broker:8883",
        "agent_id": "assistant",
        "topic_prefix": "/limulus",
        "client_id": "",
        "keep_alive": 60,
        "qos": 0
      }
    }
  }
}
```

### .security.yml (credentials)

Username and password are stored in `~/.limulus/.security.yml`, not in `config.json`:

```yaml
channel_list:
  mqtt:
    settings:
      username: your_username
      password: your_password
```

### Configuration Fields

| Field | Location | Required | Default | Description |
|-------|----------|----------|---------|-------------|
| `broker` | `settings` | Yes | — | MQTT broker URL, e.g. `tcp://host:1883`, `ssl://host:8883` |
| `agent_id` | `settings` | Yes | — | Agent identifier, used as part of the topic path |
| `topic_prefix` | `settings` | No | `/limulus` | Topic namespace prefix |
| `username` | `.security.yml` | No | — | Broker authentication username |
| `password` | `.security.yml` | No | — | Broker authentication password |
| `client_id` | `settings` | No | auto-generated | Paho client ID sent to the broker. Auto-generated as `limulus-mqtt-{agent_id}-{8-char hex}` if not set; stays fixed for the process lifetime so reconnects reuse the same ID |
| `keep_alive` | `settings` | No | `60` | MQTT keepalive interval in seconds |
| `qos` | `settings` | No | `0` | QoS level for publish and subscribe: `0`, `1`, or `2` |

### Environment Variables

All fields can be set via environment variables:

| Variable | Field |
|----------|-------|
| `LIMULUS_CHANNELS_MQTT_BROKER` | `broker` |
| `LIMULUS_CHANNELS_MQTT_AGENT_ID` | `agent_id` |
| `LIMULUS_CHANNELS_MQTT_TOPIC_PREFIX` | `topic_prefix` |
| `LIMULUS_CHANNELS_MQTT_USERNAME` | `username` |
| `LIMULUS_CHANNELS_MQTT_PASSWORD` | `password` |
| `LIMULUS_CHANNELS_MQTT_CLIENT_ID` | `client_id` |
| `LIMULUS_CHANNELS_MQTT_KEEP_ALIVE` | `keep_alive` |
| `LIMULUS_CHANNELS_MQTT_QOS` | `qos` |

---

## 🔄 Reconnection

Limulus automatically reconnects to the broker if the connection is lost, with a 5-second retry interval. On reconnect, the subscription is re-established automatically. The broker-side client ID stays the same across reconnects so the broker correctly identifies it as the same session.

---

## ⚠️ Notes

- **TLS**: SSL/TLS is supported (`ssl://` broker URL). Certificate verification is skipped by default.
- **Streaming**: Streaming responses send multiple messages to the response topic; concatenate them in order.
- **client_id vs session ID**: The `client_id` in the topic path is set by your client application and identifies the conversation session. It is separate from the broker-level client ID used by Limulus's paho connection.
- **Multiple instances**: If you run multiple Limulus instances against the same broker with the same `agent_id`, set distinct `client_id` values to avoid broker-level conflicts.
