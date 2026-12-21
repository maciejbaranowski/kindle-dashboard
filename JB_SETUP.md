# Kindle 7 (KT2) — Setup Log (JB + zabezpieczenia + Dashboard)

> Zwięzły opis faktycznie wykonanych kroków, napotkanych problemów i obejść.
> Brak danych wrażliwych (pełnego SN, adresu MAC, ścieżek lokalnych ani kluczy).

## 1. Urządzenie i środowisko docelowe

- **Model:** Kindle 7 (KT2, `WP63GW`), prefiks SN: `90C6 06`, Wi-Fi, **niezarejestrowany**.
- **Stan wyjściowy:** `Kindle 5.6.1 (2531760037)`, Airplane Mode.
- **Stan docelowy:** `Kindle 5.6.5` (`Linux 3.0.35-lab126 armv7l`, `EGLIBC 2.19`, ABI `armel`).
- **RAM / pamięć:** `255 MB` RAM, `/` `437 MB` (`~135 MB` wolnego), `/var/local` `62 MB` (`~32 MB` wolnego), `/mnt/us` `3.0 GB`.
- **Wejście (evdev):**
  - `/dev/input/event0` — `max77696-onkey` (przycisk zasilania),
  - `/dev/input/event1` — `zforce2` (czujnik dotyku IR).
- **Usługi Upstart (`/sbin/initctl`):** `lab126_gui`, `framework`, `pillow`, `powerd`.
- **FBInk:** `/var/local/kmc/bin/fbink` (z hotfixa) oraz `/mnt/us/usbnet/bin/fbink` (z USBNetwork).

## 2. Kolejność wykonania (Wariant 1 — offline)

1. **Aktualizacja `5.6.1 → 5.6.5`:**
   - Pobranie oficjalnego `update_kindle_5.6.5.bin` (S3 `G7G_FirmwareUpdates_WebDownloads`, `201 625 437` B, SHA-256 `FF32D21C6EF906C795548CB112019CB92755243BDFA0484FB5731F2259F8AB34`).
   - Wgranie do katalogu głównego `/mnt/us/` w Airplane Mode → *Settings → Update Your Kindle*.
2. **Factory Reset** przed jailbreakiem (czystszy stan pamięci *Experimental Browser*; firmware `5.6.5` zostaje). Podczas konfiguracji startowej pominięto Wi-Fi i przywrócono Airplane Mode.
3. **Jailbreak (`Branch Delay 5.6.5 JB`, `t=265675`):**
   - Wgranie 4 plików z `jb.zip` (`frame.html`, `index.html`, `jb`, `jb.html`) do `/mnt/us/`.
   - *Experimental Browser* → `file:///mnt/us/index.html` → *I Agree* → *Stage1* → *Back* → *Stage2*.
   - Gdy pasek tytułu pokazał `Run ;fc-cache in the search bar.` (uwaga: **`f`**, nie `l`; okno czasowe **120 s**), wpisanie `;fc-cache` w wyszukiwarce.
   - Komunikat w pasku tytułu zniknął po odświeżeniu paska przez `;fc-cache` — instalację klucza potwierdził dopiero następny krok.
4. **Universal Hotfix (`KindleModding/Hotfix` `v2.5.0`):**
   - Wgranie `Update_hotfix_universal.bin` (`3 743 762` B, SHA-256 `94D5C05254B70C4905392515411F620168AC238DB62C7DCBC48A1E31D5DE6C59`) → *Update Your Kindle* → uruchomienie **`Run Hotfix`** z biblioteki.
   - Usunięcie 4 plików `jb*` z roota (zostawienie `documents/Run Hotfix.run_hotfix`).
5. **Kluczowe pakiety (`MRPI`, `KUAL`, `USBNetwork`, `block_amazon`):**
   - `MRPI`: `kual-mrinstaller-1.7.N-r19303.tar.xz` (`extensions/MRInstaller`, `mrpackages/`).
   - `KUAL`: `KUAL-KDK-2.0.azw2` (`KUAL-v2.7.37-gfcb45b5-20250419.tar.xz`) → `documents/`.
   - `USBNetwork`: `Update_usbnet_0.22.N_install_pw2_and_up.bin` (`kindle-usbnet-0.22.N-r19297.tar.xz`) przez `;log mrpi` (uwaga: `usbnetlite` jest dla FW `≥ 5.16.3`, na KT2 używamy `USBNetwork 0.22.N`).
   - `DevCerts 20250419` (`Update_mkk-20250419-k5-ALL_keystore-install.bin`) — przygotowany, ale nie był już konieczny: `Update_hotfix_universal.bin v2.5.0` wgrał już aktualny keystore (`12 473` B, identyczny z `/var/local/mkk/developer.keystore`), a `KUAL` otwiera się bez błędów.
   - `block_amazon-v1.0.1.zip` (`t=370520`, SHA-1 `f2ad70b9b3510f821a449953721054112387a7cc`) → `extensions/block_amazon/`.
   - `cacert.pem` (`curl.se/ca/cacert.pem`) → `/mnt/us/apps/certs/cacert.pem` (dla TLS 1.2/1.3 w aplikacjach Go).
6. **SSH po USB (`USBNetwork 0.22.N`):**
   - Klucz RSA 4096-bit zapisany do `/mnt/us/usbnet/etc/authorized_keys` (końce linii **`LF`**).
   - Bezpieczna konfiguracja `usbnet/etc/config` (`LF`): `KINDLE_IP=192.168.15.244`, `USE_WIFI="false"`, `USE_OPENSSH="false"` (Dropbear, tylko po USB).
   - Włączenie trybu sieciowego przez zmianę `usbnet/DISABLED_auto` → `usbnet/auto` i restart (adres hosta: `192.168.15.201/24`, Kindle: `192.168.15.244`).

## 3. Zabezpieczenia po jailbreaku

- **Backup:** kopia `/etc/hosts`, `/etc/uks/` oraz `/var/local/java/keystore/` w `/mnt/us/backup_postjb/` i lokalnie w `work/backup_postjb/` (ignorowane w `.gitignore`).
- **Klucz OTA/JB (`/etc/uks/pubdevkey01.pem`):** `272` B, MD5 `7130ce39bb3596c5067cabb377c7a9ed` (`uks.sqsh` wprowadzono dopiero w FW `5.15.1.1`, nie dotyczy `5.6.5`).
- **Keystore Kindletów (`/var/local/java/keystore/developer.keystore`):** `12 473` B, MD5 `327eecba25902a2ff7270291a97205f8` (identyczny z `/var/local/mkk/developer.keystore`).
- **Blokada OTA (`<= 5.10.x`):** pusty **katalog** `/mnt/us/update.bin.tmp.partial`.
- **Blokada domen Amazonu (`/etc/hosts`):** wklejony blok `# BEGIN block_amazon` … `# END block_amazon` z `block_amazon-v1.0.1` (32 wpisy `127.0.0.1`), `rootfs` przywrócony do `ro`.
  - **NTP pozostawione odblokowane** (`#127.0.0.1 kindle-time.amazon.com`, `#127.0.0.1 ntp-g7g.amazon.com`) — bez poprawnego zegara weryfikacja TLS w aplikacjach Go nie zadziała.
- **Dostęp `root`:** logowanie kluczem SSH w sieci USB-only (bez wystawiania SSH w Wi-Fi).
- **Klucze/artefakty poza gitem:** `.gitignore` wyklucza `/work/`, `backup_postjb/`, `*.keystore`, `id_rsa*`, `*.pem`, `*.bin`, `*.zip`, `*.tar.xz` i binarkę `dashboard/kindle-dashboard`.
- **Rozszerzony `/etc/hosts` (36 wpisów):** poza listą `block_amazon-v1.0.1` dopisano blokadę `softwareupdates.amazon.com`, `kindle-updates.amazon.com`, `updates.amazon.com` i `d1s31zyz7dcc2d.cloudfront.net` (NTP pozostawione odblokowane).

## 4. Napotkane problemy i obejścia

| Problem | Przyczyna | Rozwiązanie |
|---|---|---|
| `MRPI`: `kindletool: Permission denied` (exit `126`) | Podczas uruchamiania MRPI `/mnt/us` było montowane z `noexec` (`fuse.fsp`) | Patch `mrinstaller.sh`: kopiowanie `kindletool` i `libz.so.1` do `/var/tmp/mrpi/{bin,lib}` (tmpfs z `exec`) |
| `MRPI`: `is not targeting your device [00 vs. ... C6 ...]` | `fbink -e` też nie uruchamiał się z `noexec` `/mnt/us`, więc `deviceId` był pusty (`00` zamiast `C6`) | Patch `mrinstaller.sh`: kopiowanie `fbink` do `/var/tmp/mrpi_fbink` (`chmod 755`) |
| `Update Your Kindle` wyszarzone dla `Update_mkk...bin` | Paczka instalowana przez MRPI, nie przez menu UI | Nie była wymagana — `Universal Hotfix v2.5.0` dostarczył już aktualny `developer.keystore` |
| `MRPI`: `libz.so.1: failed to map segment` dla drugiej paczki w tym samym przebiegu | Po instalacji `usbnet` w tym samym przebiegu mapowanie `libz.so.1` przestało działać | `USBNetwork` zainstalował się poprawnie (`Success! :)`); weryfikację keystore zrobiono po SSH |
| `Toggle USBNetwork` w KUAL nie przełączał trybu | `usbnet.sh` wywoływał `${KH_HACK_BINDIR}/usbnetwork` bezpośrednio z `noexec` `/mnt/us` (a komunikat statusu szedł przez `fbink` z `/mnt/us`) | Patch `usbnet.sh` na `sh "${KH_HACK_BINDIR}/usbnetwork"`, a docelowo aktywacja przez `usbnet/auto` + Restart |
| Host rozpoznał Kindle'a jako port szeregowy (`COM`) zamiast karty sieciowej | Dla `USB\VID_0525&PID_A4A2` systemowy sterownik `usbser.inf` miał wyższy priorytet niż RNDIS | Instalacja oficjalnie podpisanego sterownika Microsoft Update Catalog (`USB Ethernet/RNDIS Gadget`) |
| Skrypty wysyłane do Kindle'a przez `ssh` / `BusyBox v1.17.1` | Brak `grep -E`, znaki `CRLF`, brak `/sbin` w nieinteraktywnym `PATH` | Używać `grep -e`, końce linii `LF` (strip `\r`) i `export PATH="/sbin:/usr/sbin:/bin:/usr/bin:$PATH"` |

## 5. Aplikacja `kindle-dashboard` (Go + FBInk), sieć i autostart

- **Kompilacja:** `GOOS=linux GOARCH=arm GOARM=7,softfloat CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o kindle-dashboard .` (`go1.27.5`, statyczny ELF 32-bit ARM EABI v5, brak `PT_INTERP`/zależności od `libc`, bez `SIGILL`).
- **Sieć, NTP i HTTPS:**
  - Wi-Fi zapisane przez natywne *Settings → Wi-Fi Networks* (zaszyfrowane `/var/local/system/wifid.conf`); `USBNetwork` pozostaje USB-only (`USE_WIFI="false"`).
  - `dashboard/run.sh` uruchamia w tle `ntpdate -u -t 5 pool.ntp.org 0.pl.pool.ntp.org ntp-g7g.amazon.com`, gdy zegar ma rok `< 2025`.
  - Aplikacja Go używa własnego `crypto/tls` (TLS 1.2+) i `/mnt/us/apps/certs/cacert.pem`.
- **Tryb trwały:** domyślne `-duration 0` utrzymuje aplikację na ekranie do otrzymania `SIGINT`/`SIGTERM`/`SIGHUP`. Preferowany renderer to `/var/local/kmc/bin/fbink` (z fallbackiem do `/tmp/fbink` i `eips`).
- **Uruchamianie (`dashboard/run.sh`):** blokuje wygaszacz (`lipc-set-prop com.lab126.powerd preventScreenSaver 1`), zatrzymuje `lab126_gui`, kopiuje binarkę (oraz `fbink`, jeśli brak `/var/local/kmc/bin/fbink`) do `/tmp/`, przekazuje `SIGTERM` do procesu potomnego i w `trap` przywraca `lab126_gui` oraz `preventScreenSaver 0`.
- **Autostart przy bootowaniu (`dashboard/kindle-dashboard.conf` → `/etc/upstart/kindle-dashboard.conf`, rootfs `ro`):**
  - Startuje na `started lab126_gui` i odczekuje `sleep 12` (aż ustabilizują się `usbnet`/`sshd`, `powerd`, Wi-Fi i `/mnt/us`).
  - Uruchamia się **raz na boot** (flaga `/tmp/dashboard_autostart_done`), więc powrót do natywnego UI nie powoduje pętli restartów.
  - Log działania trafia do `/tmp/kindle-dashboard.log`.

### Bezpieczne wyjście i odzyskiwanie kontroli

Dzięki aktywnemu `usbnet/auto` dostęp `root` po SSH przez USB działa niezależnie od stanu `lab126_gui`:

- **Powrót do natywnego UI w bieżącej sesji:**
  ```sh
  /sbin/initctl stop kindle-dashboard
  ```
  *(alternatywnie `killall kindle-dashboard` — `trap` w `run.sh` przywróci `lab126_gui` i wygaszacz).*
- **Pominięcie autostartu przy kolejnym boocie (kill-switch):**
  ```sh
  touch /mnt/us/STOP_APP
  ```
  *(ponowne włączenie: `rm /mnt/us/STOP_APP`).*
- **Trwałe usunięcie autostartu:**
  ```sh
  mntroot rw && rm -f /etc/upstart/kindle-dashboard.conf && mntroot ro
  ```
