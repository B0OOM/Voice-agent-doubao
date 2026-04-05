#include <atomic>
#include <chrono>
#include <condition_variable>
#include <cstdint>
#include <cstdlib>
#include <cstring>
#include <iostream>
#include <map>
#include <mutex>
#include <sstream>
#include <string>
#include <thread>
#include <vector>

#include "bytertc_engine.h"
#include "bytertc_room.h"
#include "bytertc_room_event_handler.h"

namespace {

using namespace bytertc;

struct Options {
    std::string app_id;
    std::string room_id;
    std::string user_id;
    std::string token;
    std::string source_language;
};

std::mutex g_output_mutex;

std::string json_escape(const std::string& input) {
    std::ostringstream escaped;
    for (char ch : input) {
        switch (ch) {
        case '\\':
            escaped << "\\\\";
            break;
        case '"':
            escaped << "\\\"";
            break;
        case '\b':
            escaped << "\\b";
            break;
        case '\f':
            escaped << "\\f";
            break;
        case '\n':
            escaped << "\\n";
            break;
        case '\r':
            escaped << "\\r";
            break;
        case '\t':
            escaped << "\\t";
            break;
        default:
            if (static_cast<unsigned char>(ch) < 0x20) {
                escaped << "\\u";
                const char* hex = "0123456789abcdef";
                escaped << "00";
                escaped << hex[(ch >> 4) & 0x0f];
                escaped << hex[ch & 0x0f];
            } else {
                escaped << ch;
            }
        }
    }
    return escaped.str();
}

std::string base64_encode(const uint8_t* data, size_t size) {
    static const char alphabet[] =
        "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";

    std::string encoded;
    encoded.reserve(((size + 2) / 3) * 4);

    for (size_t index = 0; index < size; index += 3) {
        const uint32_t octet_a = index < size ? data[index] : 0;
        const uint32_t octet_b = index + 1 < size ? data[index + 1] : 0;
        const uint32_t octet_c = index + 2 < size ? data[index + 2] : 0;

        const uint32_t triple = (octet_a << 16) | (octet_b << 8) | octet_c;

        encoded.push_back(alphabet[(triple >> 18) & 0x3f]);
        encoded.push_back(alphabet[(triple >> 12) & 0x3f]);
        encoded.push_back(index + 1 < size ? alphabet[(triple >> 6) & 0x3f] : '=');
        encoded.push_back(index + 2 < size ? alphabet[triple & 0x3f] : '=');
    }

    return encoded;
}

void emit_json(const std::string& payload) {
    std::lock_guard<std::mutex> lock(g_output_mutex);
    std::cout << payload << std::endl;
}

void emit_log(const std::string& level, const std::string& message, const std::string& detail = "") {
    std::ostringstream payload;
    payload << "{\"type\":\"log\",\"level\":\"" << json_escape(level)
            << "\",\"message\":\"" << json_escape(message) << "\"";
    if (!detail.empty()) {
        payload << ",\"detail\":\"" << json_escape(detail) << "\"";
    }
    payload << "}";
    emit_json(payload.str());
}

void emit_error(const std::string& message, const std::string& detail = "") {
    std::ostringstream payload;
    payload << "{\"type\":\"error\",\"message\":\"" << json_escape(message) << "\"";
    if (!detail.empty()) {
        payload << ",\"detail\":\"" << json_escape(detail) << "\"";
    }
    payload << "}";
    emit_json(payload.str());
}

void emit_binary_message(const char* scope, const char* uid, const uint8_t* message, int size) {
    std::ostringstream payload;
    payload << "{\"type\":\"binary_message\",\"scope\":\"" << json_escape(scope)
            << "\",\"senderUserId\":\"" << json_escape(uid ? uid : "")
            << "\",\"payloadBase64\":\"" << base64_encode(message, static_cast<size_t>(size)) << "\"}";
    emit_json(payload.str());
}

void emit_connection_state(ConnectionState state) {
    std::ostringstream payload;
    payload << "{\"type\":\"connection_state\",\"state\":" << static_cast<int>(state) << "}";
    emit_json(payload.str());
}

void emit_mic_level(int linear_volume, int nonlinear_volume, int vad) {
    std::ostringstream payload;
    payload << "{\"type\":\"mic_level\",\"linearVolume\":" << linear_volume
            << ",\"nonlinearVolume\":" << nonlinear_volume
            << ",\"vad\":" << vad << "}";
    emit_json(payload.str());
}

class EngineHandler final : public IRTCEngineEventHandler {
public:
    void onError(int err) override {
        emit_error("rtc engine error", std::to_string(err));
    }

    void onWarning(int warn) override {
        emit_log("warn", "rtc engine warning", std::to_string(warn));
    }

    void onConnectionStateChanged(ConnectionState state) override {
        emit_connection_state(state);
    }

    void onLocalAudioPropertiesReport(const LocalAudioPropertiesInfo* audio_properties_infos,
                                      int audio_properties_info_number) override {
        if (audio_properties_infos == nullptr || audio_properties_info_number <= 0) {
            return;
        }

        int linear_volume = 0;
        int nonlinear_volume = -127;
        int vad = -1;

        for (int index = 0; index < audio_properties_info_number; index += 1) {
            const auto& properties = audio_properties_infos[index].audio_properties_info;
            if (properties.linear_volume > linear_volume) {
                linear_volume = properties.linear_volume;
            }
            if (properties.nonlinear_volume > nonlinear_volume) {
                nonlinear_volume = properties.nonlinear_volume;
            }
            if (properties.vad > vad) {
                vad = properties.vad;
            }
        }

        emit_mic_level(linear_volume, nonlinear_volume, vad);
    }

    void onLocalAudioStateChanged(IAudioSource*, LocalAudioStreamState state, LocalAudioStreamError error) override {
        std::ostringstream detail;
        detail << "state=" << static_cast<int>(state) << ", error=" << static_cast<int>(error);
        emit_log("info", "local audio state changed", detail.str());
    }

    void onFirstLocalAudioFrame(IAudioSource*) override {
        emit_log("success", "first local audio frame captured");
    }

    void onFirstRemoteAudioFrame(const char* stream_id, const StreamInfo& stream_info) override {
        std::ostringstream detail;
        detail << "stream=" << (stream_id ? stream_id : "") << ", user=" << (stream_info.user_id ? stream_info.user_id : "");
        emit_log("success", "first remote audio frame received", detail.str());
    }

    void onRemoteAudioStateChanged(const char* stream_id, const StreamInfo& stream_info,
                                   RemoteAudioState state, RemoteAudioStateChangeReason reason) override {
        std::ostringstream detail;
        detail << "stream=" << (stream_id ? stream_id : "")
               << ", user=" << (stream_info.user_id ? stream_info.user_id : "")
               << ", state=" << static_cast<int>(state)
               << ", reason=" << static_cast<int>(reason);
        emit_log("info", "remote audio state changed", detail.str());
    }
};

class RoomHandler final : public IRTCRoomEventHandler {
public:
    void BindRoom(IRTCRoom* room) {
        room_ = room;
    }

    void onRoomStateChanged(const char* room_id, const char* uid, int state, const char* extra_info) override {
        if (state == 0) {
            std::ostringstream payload;
            payload << "{\"type\":\"joined\",\"roomId\":\"" << json_escape(room_id ? room_id : "")
                    << "\",\"userId\":\"" << json_escape(uid ? uid : "") << "\"";
            if (extra_info && std::strlen(extra_info) > 0) {
                payload << ",\"detail\":\"" << json_escape(extra_info) << "\"";
            }
            payload << "}";
            emit_json(payload.str());
            return;
        }

        emit_error("rtc room state changed", extra_info ? extra_info : std::to_string(state));
    }

    void onLeaveRoom(const RtcRoomStats&) override {
        emit_json("{\"type\":\"left\"}");
    }

    void onRoomBinaryMessageReceived(const char* uid, int size, const uint8_t* message) override {
        emit_binary_message("room", uid, message, size);
    }

    void onRoomBinaryMessageReceived(int64_t, const char* uid, const uint8_t* message, int size) override {
        emit_binary_message("room", uid, message, size);
    }

    void onUserBinaryMessageReceived(const char* uid, int size, const uint8_t* message) override {
        emit_binary_message("user", uid, message, size);
    }

    void onUserBinaryMessageReceived(int64_t, const char* uid, const uint8_t* message, int size) override {
        emit_binary_message("user", uid, message, size);
    }

    void onUserJoined(const UserInfo& user_info) override {
        emit_log("info", "remote user joined", user_info.uid ? user_info.uid : "");
    }

    void onUserLeave(const char* uid, UserOfflineReason reason) override {
        std::ostringstream detail;
        detail << "user=" << (uid ? uid : "") << ", reason=" << static_cast<int>(reason);
        emit_log("info", "remote user left", detail.str());
    }

    void onUserPublishStreamAudio(const char* stream_id, const StreamInfo& stream_info, bool is_publish) override {
        std::ostringstream detail;
        detail << "stream=" << (stream_id ? stream_id : "")
               << ", user=" << (stream_info.user_id ? stream_info.user_id : "")
               << ", room=" << (stream_info.room_id ? stream_info.room_id : "")
               << ", publish=" << (is_publish ? "true" : "false");
        emit_log("info", "remote user publish audio", detail.str());

        if (room_ == nullptr || stream_id == nullptr || std::strlen(stream_id) == 0) {
            return;
        }

        const int subscribe_result = room_->subscribeStreamAudio(stream_id, is_publish);
        std::ostringstream subscribe_detail;
        subscribe_detail << "stream=" << stream_id
                         << ", user=" << (stream_info.user_id ? stream_info.user_id : "")
                         << ", subscribe=" << (is_publish ? "true" : "false")
                         << ", result=" << subscribe_result;
        if (subscribe_result == 0) {
            emit_log("info", "explicit subscribe audio", subscribe_detail.str());
            return;
        }
        emit_log("warn", "explicit subscribe audio failed", subscribe_detail.str());
    }

    void onUserPublishStreamVideo(const char* stream_id, const StreamInfo& stream_info, bool is_publish) override {
        std::ostringstream detail;
        detail << "stream=" << (stream_id ? stream_id : "")
               << ", user=" << (stream_info.user_id ? stream_info.user_id : "")
               << ", room=" << (stream_info.room_id ? stream_info.room_id : "")
               << ", publish=" << (is_publish ? "true" : "false");
        emit_log("info", "remote user publish video", detail.str());
    }

    void onSubtitleStateChanged(SubtitleState state, SubtitleErrorCode error_code, const char* error_message) override {
        std::ostringstream detail;
        detail << "state=" << static_cast<int>(state) << ", code=" << static_cast<int>(error_code);
        if (error_message && std::strlen(error_message) > 0) {
            detail << ", message=" << error_message;
        }
        emit_log("info", "subtitle state changed", detail.str());
    }

    void onAudioSubscribeStateChanged(const char* stream_id, const StreamInfo& stream_info,
                                      SubscribeState state, SubscribeStateChangeReason reason) override {
        std::ostringstream detail;
        detail << "stream=" << (stream_id ? stream_id : "")
               << ", user=" << (stream_info.user_id ? stream_info.user_id : "")
               << ", state=" << static_cast<int>(state)
               << ", reason=" << static_cast<int>(reason);
        emit_log("info", "audio subscribe state changed", detail.str());
    }

private:
    IRTCRoom* room_ = nullptr;
};

class NativeSession {
public:
    explicit NativeSession(Options options)
        : options_(std::move(options)) {}

    bool Start() {
        EngineConfig config;
        config.app_id = options_.app_id.c_str();

        engine_ = IRTCEngine::createRTCEngine(config, &engine_handler_);
        if (engine_ == nullptr) {
            emit_error("create rtc engine failed");
            return false;
        }

        const int audio_scenario_result = engine_->setAudioScenario(kAudioScenarioTypeAiClient);
        if (audio_scenario_result != 0) {
            emit_log("warn", "set audio scenario failed", std::to_string(audio_scenario_result));
        } else {
            emit_log("info", "set audio scenario", "ai_client");
        }

        const int playback_volume_result = engine_->setPlaybackVolume(400);
        if (playback_volume_result != 0) {
            emit_log("warn", "set playback volume failed", std::to_string(playback_volume_result));
        } else {
            emit_log("info", "set playback volume", "volume=400");
        }

        room_ = engine_->createRTCRoom(options_.room_id.c_str());
        if (room_ == nullptr) {
            emit_error("create rtc room failed");
            return false;
        }

        if (room_->setRTCRoomEventHandler(&room_handler_) != 0) {
            emit_error("set room event handler failed");
            return false;
        }
        room_handler_.BindRoom(room_);

        UserInfo user_info;
        user_info.uid = options_.user_id.c_str();
        user_extra_info_ = "{\"source_language\":\"" + options_.source_language + "\",\"user_id\":\"" +
                           options_.user_id + "\",\"user_name\":\"" + options_.user_id + "\"}";
        user_info.extra_info = user_extra_info_.c_str();

        RTCRoomConfig room_config;
        room_config.is_auto_publish_audio = true;
        room_config.is_auto_publish_video = false;
        room_config.is_auto_subscribe_audio = true;
        room_config.is_auto_subscribe_video = false;

        const int join_result = room_->joinRoom(options_.token.c_str(), user_info, true, room_config);
        if (join_result != 0) {
            emit_error("join room failed", std::to_string(join_result));
            return false;
        }

        const int capture_result = engine_->startAudioCapture();
        if (capture_result != 0) {
            emit_error("start audio capture failed", std::to_string(capture_result));
            return false;
        }

        AudioPropertiesConfig audio_properties_config;
        audio_properties_config.interval = 300;
        audio_properties_config.enable_vad = true;
        const int audio_properties_result = engine_->enableAudioPropertiesReport(audio_properties_config);
        if (audio_properties_result != 0) {
            emit_error("enable audio properties report failed", std::to_string(audio_properties_result));
            return false;
        }

        const int publish_result = room_->publishStreamAudio(true);
        if (publish_result != 0) {
            emit_error("publish audio stream failed", std::to_string(publish_result));
            return false;
        }

        const int remote_room_volume_result = room_->setRemoteRoomAudioPlaybackVolume(400);
        if (remote_room_volume_result != 0) {
            emit_log("warn", "set remote room playback volume failed", std::to_string(remote_room_volume_result));
        } else {
            emit_log("info", "set remote room playback volume", "volume=400");
        }

        emit_log("info", "native rtc helper started");
        return true;
    }

    void WaitForStop() {
        std::string line;
        while (std::getline(std::cin, line)) {
            if (line == "stop") {
                break;
            }
        }
    }

    void Shutdown() {
        if (room_ != nullptr) {
            room_->leaveRoom();
            std::this_thread::sleep_for(std::chrono::milliseconds(200));
            room_->destroy();
            room_ = nullptr;
        }

        if (engine_ != nullptr) {
            engine_->stopAudioCapture();
            IRTCEngine::destroyRTCEngine();
            engine_ = nullptr;
        }

        emit_json("{\"type\":\"stopped\"}");
    }

private:
    Options options_;
    EngineHandler engine_handler_;
    RoomHandler room_handler_;
    IRTCEngine* engine_ = nullptr;
    IRTCRoom* room_ = nullptr;
    std::string user_extra_info_;
};

bool ParseArguments(int argc, char** argv, Options* options) {
    std::map<std::string, std::string*> mappings = {
        {"--app-id", &options->app_id},
        {"--room-id", &options->room_id},
        {"--user-id", &options->user_id},
        {"--token", &options->token},
        {"--source-language", &options->source_language},
    };

    for (int index = 1; index < argc; index += 1) {
        const std::string key = argv[index];
        auto it = mappings.find(key);
        if (it == mappings.end()) {
            emit_error("unknown argument", key);
            return false;
        }
        if (index + 1 >= argc) {
            emit_error("missing argument value", key);
            return false;
        }
        *it->second = argv[index + 1];
        index += 1;
    }

    return !options->app_id.empty() && !options->room_id.empty() && !options->user_id.empty() &&
           !options->token.empty() && !options->source_language.empty();
}

}  // namespace

int main(int argc, char** argv) {
    Options options;
    if (!ParseArguments(argc, argv, &options)) {
        emit_error("invalid arguments");
        return 1;
    }

    NativeSession session(options);
    if (!session.Start()) {
        session.Shutdown();
        return 1;
    }

    session.WaitForStop();
    session.Shutdown();
    return 0;
}
