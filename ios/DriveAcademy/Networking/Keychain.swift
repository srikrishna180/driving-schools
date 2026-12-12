import Foundation
import Security

// The token lives in the Keychain, not UserDefaults.
//
// UserDefaults is a plist in the app container: readable from a backup, and
// not encrypted at rest. This token is a session — a month long, and it
// opens every learner's contact details and the school's diary — so it
// belongs where the system encrypts it.
//
// afterFirstUnlock rather than whenUnlocked: the app refreshes in the
// background when iOS wakes it, which can happen while the phone is locked.
enum Keychain {
    private static let service = "au.driveacademy.staff"
    private static let account = "apiToken"

    static func read() -> String? {
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account,
            kSecReturnData as String: true,
            kSecMatchLimit as String: kSecMatchLimitOne,
        ]
        var item: CFTypeRef?
        guard SecItemCopyMatching(query as CFDictionary, &item) == errSecSuccess,
              let data = item as? Data,
              let token = String(data: data, encoding: .utf8),
              !token.isEmpty
        else { return nil }
        return token
    }

    static func write(_ token: String) {
        // Delete first. SecItemUpdate needs a different code path for "not
        // there yet", and there is only ever one token.
        delete()
        let attributes: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account,
            kSecValueData as String: Data(token.utf8),
            kSecAttrAccessible as String: kSecAttrAccessibleAfterFirstUnlock,
        ]
        SecItemAdd(attributes as CFDictionary, nil)
    }

    static func delete() {
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account,
        ]
        SecItemDelete(query as CFDictionary)
    }
}
