import CryptoKit
import SwiftUI

private struct SceneMenuConfig: Decodable {
    let id: String
    let title: String
}

private struct SceneFieldConfig: Decodable {
    let label: String
    let isProtected: Bool
}

private struct SceneStepConfig: Decodable {
    let heading: String
    let order: [String]
    let primary: SceneFieldConfig
    let aux: SceneFieldConfig
    let submitLabel: String
}

private struct SceneIDs: Decodable {
    let loading: String
    let root: String
    let heading: String
    let primary: String
    let aux: String
    let submit: String
    let message: String
    let primary2: String
    let aux2: String
    let done: String
    let echo: String
    let token: String
}

private struct SceneMessages: Decodable {
    let missing: String
    let short: String
    let unavailable: String
}

private struct SceneConfig: Decodable {
    let run: String
    let suffix: String
    let variant: Int
    let menu: SceneMenuConfig
    let title: String
    let salt: String
    let minLength: Int
    let ids: SceneIDs
    let steps: [SceneStepConfig]
    let messages: SceneMessages
}

private struct SceneSubmitReply: Decodable {
    let ok: Bool?
    let message: String?
    let account: String?
    let welcomeToken: String?
    let error: String?
}

private func bytesToHex<S: Sequence>(_ bytes: S) -> String where S.Element == UInt8 {
    bytes.map { String(format: "%02x", Int($0)) }.joined()
}

func sceneSuffix(run: String) -> String {
    let digest = SHA256.hash(data: Data(("vilox-lab-scene:" + run).utf8))
    return bytesToHex(digest.prefix(6))
}

func sceneMenuId(suffix: String) -> String {
    "lab-nav-q-\(suffix)"
}

func sceneMenuTitle(suffix: String) -> String {
    "Scene \(suffix.prefix(6))"
}

private func sceneDigest(salt: String, value: String) -> String {
    var data = Data((salt + ":").utf8)
    data.append(Data(value.utf8))
    return bytesToHex(SHA256.hash(data: data))
}

struct UnseenScreen: View {
    @State private var config: SceneConfig?
    @State private var loadFailed = false
    @State private var step = 0
    @State private var primary1 = ""
    @State private var aux1 = ""
    @State private var primary2 = ""
    @State private var aux2 = ""
    @State private var message = ""
    @State private var busy = false
    @State private var completedMessage = ""
    @State private var completedAccount = ""
    @State private var welcomeToken = ""

    private let localSuffix = sceneSuffix(run: LabConfig.run)

    private var suffix: String { config?.suffix ?? localSuffix }
    private var rootID: String { config?.ids.root ?? "q-\(suffix)-0" }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 8) {
                if let cfg = config {
                    content(cfg)
                } else if loadFailed {
                    Text("Unavailable \(suffix.prefix(6))")
                        .foregroundStyle(.red)
                        .accessibilityIdentifier("q-\(suffix)-5")
                } else {
                    ProgressView()
                        .accessibilityIdentifier("q-\(suffix)-w")
                }
            }
            .padding()
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .accessibilityIdentifier(rootID)
        .task { await loadConfig() }
    }

    @ViewBuilder
    private func content(_ cfg: SceneConfig) -> some View {
        if !completedMessage.isEmpty {
            Text(completedMessage)
                .font(.headline)
                .accessibilityIdentifier(cfg.ids.done)
            Text(completedAccount)
                .accessibilityIdentifier(cfg.ids.echo)
            Text(welcomeToken)
                .accessibilityIdentifier(cfg.ids.token)
        } else if step == 0 {
            let page = cfg.steps[0]
            Text(page.heading)
                .font(.headline)
                .accessibilityIdentifier(cfg.ids.heading)
            if page.order.first == "primary" {
                sceneField($primary1, label: page.primary.label, isProtected: page.primary.isProtected, id: cfg.ids.primary)
                sceneField($aux1, label: page.aux.label, isProtected: page.aux.isProtected, id: cfg.ids.aux)
            } else {
                sceneField($aux1, label: page.aux.label, isProtected: page.aux.isProtected, id: cfg.ids.aux)
                sceneField($primary1, label: page.primary.label, isProtected: page.primary.isProtected, id: cfg.ids.primary)
            }
            Button(page.submitLabel) { advance(cfg) }
                .buttonStyle(.borderedProminent)
                .frame(maxWidth: .infinity)
                .accessibilityIdentifier(cfg.ids.submit)
            if !message.isEmpty {
                Text(message)
                    .foregroundStyle(.red)
                    .accessibilityIdentifier(cfg.ids.message)
            }
        } else {
            let page = cfg.steps[1]
            Text(page.heading)
                .font(.headline)
                .accessibilityIdentifier(cfg.ids.heading)
            if page.order.first == "primary" {
                sceneField($primary2, label: page.primary.label, isProtected: page.primary.isProtected, id: cfg.ids.primary2)
                sceneField($aux2, label: page.aux.label, isProtected: page.aux.isProtected, id: cfg.ids.aux2)
            } else {
                sceneField($aux2, label: page.aux.label, isProtected: page.aux.isProtected, id: cfg.ids.aux2)
                sceneField($primary2, label: page.primary.label, isProtected: page.primary.isProtected, id: cfg.ids.primary2)
            }
            Button(page.submitLabel) { submit(cfg) }
                .buttonStyle(.borderedProminent)
                .frame(maxWidth: .infinity)
                .disabled(busy)
                .accessibilityIdentifier(cfg.ids.submit)
            if !message.isEmpty {
                Text(message)
                    .foregroundStyle(.red)
                    .accessibilityIdentifier(cfg.ids.message)
            }
        }
    }

    @ViewBuilder
    private func sceneField(_ binding: Binding<String>, label: String, isProtected: Bool, id: String) -> some View {
        if isProtected {
            SecureField(label, text: binding)
                .textFieldStyle(.roundedBorder)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .accessibilityLabel(label)
                .accessibilityIdentifier(id)
        } else {
            TextField(label, text: binding)
                .textFieldStyle(.roundedBorder)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .accessibilityLabel(label)
                .accessibilityIdentifier(id)
        }
    }

    @MainActor
    private func loadConfig() async {
        loadFailed = false
        do {
            let (code, data) = try await Net.get("/api/scene/config")
            guard code == 200 else {
                loadFailed = true
                return
            }
            let parsed = try JSONDecoder().decode(SceneConfig.self, from: data)
            guard parsed.steps.count >= 2 else {
                loadFailed = true
                return
            }
            config = parsed
        } catch {
            if !Task.isCancelled {
                loadFailed = true
            }
        }
    }

    @MainActor
    private func advance(_ cfg: SceneConfig) {
        message = ""
        if primary1.isEmpty || aux1.isEmpty {
            message = cfg.messages.missing
            return
        }
        aux1 = ""
        primary2 = ""
        aux2 = ""
        step = 1
    }

    @MainActor
    private func submit(_ cfg: SceneConfig) {
        guard !busy else { return }
        message = ""
        if primary2.isEmpty {
            message = cfg.messages.missing
            return
        }
        if primary2.utf16.count < cfg.minLength {
            message = cfg.messages.short
            return
        }
        let digest = sceneDigest(salt: cfg.salt, value: primary2)
        let reference = primary1
        primary2 = ""
        aux2 = ""
        busy = true
        Task { await send(cfg, reference: reference, digest: digest) }
    }

    @MainActor
    private func send(_ cfg: SceneConfig, reference: String, digest: String) async {
        defer { busy = false }
        do {
            let (code, data) = try await Net.post("/api/scene/submit", json: [
                "page": cfg.suffix,
                "ref": reference,
                "digest": digest,
            ])
            let reply = try? JSONDecoder().decode(SceneSubmitReply.self, from: data)
            if code == 200 {
                guard let reply, reply.ok == true,
                      let token = reply.welcomeToken, !token.isEmpty,
                      let account = reply.account, !account.isEmpty,
                      let done = reply.message, !done.isEmpty else {
                    message = cfg.messages.unavailable
                    return
                }
                completedMessage = done
                completedAccount = account
                welcomeToken = token
                message = ""
            } else if code == 401 || code == 409 {
                let serverMessage = reply?.message ?? ""
                message = serverMessage.isEmpty ? cfg.messages.unavailable : serverMessage
            } else {
                message = cfg.messages.unavailable
            }
        } catch {
            if !Task.isCancelled {
                message = cfg.messages.unavailable
            }
        }
    }
}
