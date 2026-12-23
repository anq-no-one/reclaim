# Releasing reclaim

```sh
bin/release.sh 0.1.0
```

The script tests, builds a universal binary, signs it with Developer ID, puts it in a disk image, notarizes and staples the image, and publishes a GitHub release `v0.1.0` with these files:

| File | Use |
|---|---|
| `reclaim.dmg` | The stable download link: `releases/latest/download/reclaim.dmg`. `reclaim update` installs it from the latest tag |
| `reclaim-0.1.0.dmg` | The same image under its version |

`reclaim update` reads the latest release, and installs the binary only if it is signed by team `R3XFQ7K885` with a Developer ID certificate and the identifier `com.andrii.reclaim`.

Before a release:

- The **Developer ID Application** certificate and its private key are in the login keychain. On a new Mac, import them or create a new certificate in the Apple Developer account.
- The App Store Connect API key comes from 1Password, `Home/colouring - App Store Connect API`. Set `RECLAIM_OP_ASC_KEY_ITEM` to use another item.
