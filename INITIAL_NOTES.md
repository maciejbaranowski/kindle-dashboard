# Kindle 7 (KT2) — Initial Jailbreak & App Notes

> **Status:** research zakończony (read-only), brak zmian na urządzeniu.
> **Bezpieczeństwo:** nie zapisywać w repozytorium pełnego numeru seryjnego ani adresu MAC.

## 1. Profil urządzenia

- **Model:** Amazon Kindle 7 (7. generacja, 2014, Wi-Fi), oznaczenie `WP63GW`, nazwa kodowa `KT2` / `BASIC`
- **Prefiks numeru seryjnego:** `90C6`
- **Aktualny firmware:** `Kindle 5.6.1 (2531760037)` (offline / Airplane Mode)
- **Wolne miejsce:** `2 811 MB` (4 GB pamięci flash)
- **Ostatni oficjalny firmware (EOL dla KT2):** `5.12.2.2`
- **Rejestracja Amazon / reklamy (Special Offers):** do sprawdzenia fizycznie przed startem
- **Cel końcowy:** lekka natywna aplikacja dotykowa — statyczna binarka Go (`CGO_ENABLED=0`, `GOARCH=arm` / soft-float `armel`) + `FBInk` + dotyk IR `evdev` + SSH + blokada OTA + HTTPS (Open-Meteo, MPK Wrocław, Google Routes)

## 2. Dlaczego kreator `kindlemodding.org` odrzucił `5.6.1`

Na `https://kindlemodding.org/jailbreak-wizard.html` (`90C6` rozpoznawany jako `Kindle (7th Generation)`):
- Dla `5.6.1` (niezależnie od 6 kombinacji rejestracja `Yes`/`No` × reklamy `Yes`/`No`/`I am unsure`) kreator zwraca bezwarunkowo: *"Unfortunately, no jailbreaks are available at the moment."*
- Próg przełączenia to **`5.6.1.1`**: od tej wersji aż do `5.12.2.2` kreator wskazuje **WinterBreak2** (oraz **WinterBreak**, jeśli rejestracja = `Yes`).
- Na `5.6.1` nie ma programowej metody jailbreaka (`K5 JB` kończy się na `5.4.4.2`, KT2 nie może zrobić downgrade'u bez JB/UART, a `Factory JB` wymaga obrazu fabrycznego `5.6.0`). Jedyną opcją bez aktualizacji jest sprzętowy **Popcorn** (rozbiórka obudowy, pady `TP1706`/`TM401`).

## 3. Wybrane ścieżki

### Wariant 1 (główny): `5.6.1` → `5.6.5` offline + `Branch Delay 5.6.5 JB` + `Universal Hotfix`
- Ręczna aktualizacja po USB (w Airplane Mode) do `5.6.5`.
- Offline'owy jailbreak przez Experimental Browser (`file:///mnt/us/index.html`) — bez Wi-Fi, konta Amazon i Kindle Store. Potwierdzony na `90c6 06` (`t=270609`).
- **Ważne (2024–2026):** nie używać starych hotfixów `1.15.N`/`1.16.N` ani `MKK 20141129` (wygasłe certyfikaty). Użyć **`Update_hotfix_universal.bin`** (lub `DevCerts 20250419` + `KUAL v2.7.37-20250419`).
- **Blokada OTA:** katalog `update.bin.tmp.partial` (`<= 5.10.x`). `;log mrpi` działa.
- **Po włączeniu Wi-Fi:** jeśli Kindle jest niezarejestrowany, zablokować domeny Amazonu w `/etc/hosts` (`t=370520`), **zostawiając NTP odblokowane** (poprawny zegar jest wymagany do weryfikacji TLS).
- **Zaleta:** zachowuje możliwość późniejszej aktualizacji wyżej; powrót z `5.12.2.2` do `5.6.5` bez JB/UART nie jest możliwy.

### Wariant 2 (zapasowy): `5.6.1` → `5.12.2.2` + `WinterBreak2` (lub offline `WatchThis` / `LanguageBreak`)
- Stosować, jeśli oficjalny `update_kindle_5.6.5.bin` okaże się niedostępny albo jeśli docelowo będzie potrzebny nowszy stos `hdnext` / `KPM`.
- Oficjalny link podawany przez `kindlemodding.org`: `https://s3.amazonaws.com/firmwaredownloads/update_kindle_5.12.2.2.bin` (EOL dla KT2).
- `WinterBreak2` wymaga Wi-Fi (otwarcie `https://penguins184.xyz/wb2`), **nie** wymaga konta Amazon ani Store. Przed włączeniem Wi-Fi zapełnić pamięć zostawiając **50–90 MB** wolnego (`prevent-auto-update`).
- **Nie polegać wyłącznie na oryginalnym `WinterBreak`** — w `07.2026` odnotowano awarię na `KT2` `90C6` / `5.12.2.2` (`t=374449`).
- **`KindleBreak` nie działa na `5.12.2.2`**. `WatchThis` wymaga dokładnie `5.12.2.2` (błąd wersji blokuje w Demo Menu, `t=350168`).

## 4. Notatki techniczne dla aplikacji Go po jailbreaku

- **Sieć i HTTPS na `5.6.5`:** systemowy `curl`/OpenSSL zatrzymuje się na TLS 1.0, ale statyczna binarka Go (`CGO_ENABLED=0`) używa własnego `crypto/tls` (TLS 1.2/1.3). Trzeba osadzić/dołączyć **aktualną paczkę certyfikatów CA** (`x509`) i utrzymać działający czas systemowy (NTP).
- **ABI:** wszystkie wersje firmware Kindle `< 5.16.3` (w tym `5.6.5` i `5.12.2.2` na KT2) używają **`armel`** (soft-float), nie `armhf` (`t=373444`).
- **Dotyk IR (`evdev`):** na Kindle 7 (`WP63GW`) framework nie przejmuje dotyku na wyłączność; domyślne urządzenie to `event1` (fallback `event0`/`event2`, potwierdzone w `08.2026`, `t=374932`).
- **Sterowanie ekranem / zasilaniem:** `FBInk` (binarka / bindingi), `stop framework`, `lipc-set-prop` (`powerd`/`pillow`), SSH przez `USBNetwork 0.22.N` lub `usbnetlite`.

## 5. Checklista przed startem

- [ ] Kindle w **Airplane Mode** (Wi-Fi wyłączone)
- [ ] Sprawdzić w *Device info* status **rejestracji konta Amazon** i **reklam (Special Offers)**
- [ ] Sprawdzić kabel USB (z transferem danych) i dostęp do pamięci masowej na PC
- [ ] Zweryfikować dostępność i sumę/pochodzenie oficjalnego `update_kindle_5.6.5.bin` (S3 / MobileRead `p=3317567`)
- [ ] Mieć przygotowane narzędzie do wypakowania archiwów (np. 7-Zip) i naładowaną baterię

## 6. Kluczowe źródła i niezweryfikowane punkty

- Kreator i wiki:
  - `https://kindlemodding.org/jailbreak-wizard.html`
  - `https://kindlemodding.org/jailbreaking/WinterBreak2/`
  - `https://kindlemodding.org/jailbreaking/WinterBreak/`
  - `https://kindlemodding.org/firmware-and-flashing/downloading-updates.html`
  - `https://kindlemodding.org/jailbreaking/Legacy/WatchThis/`
  - `https://kindlemodding.org/jailbreaking/Legacy/Popcorn/KT2.html`
- MobileRead:
  - `5.6.5 JB`: `https://www.mobileread.com/forums/showthread.php?t=265675`
  - `5.6.5 pass/fail` (`90c6 06`): `https://www.mobileread.com/forums/showthread.php?t=270609`
  - Linki S3 `5.6.5`: `https://www.mobileread.com/forums/showpost.php?p=3317567&postcount=995`
  - `Open Sesame` (JB index): `https://www.mobileread.com/forums/showthread.php?t=320564`
  - `Tools Snapshots` (`DevCerts 20250419`, `KUAL`, `USBNet`, `MRPI`): `https://www.mobileread.com/forums/showthread.php?t=225030`
  - Wygasłe hotfixy / `Universal Hotfix`: `t=376577`, `t=264432`
  - Blokada Amazon `/etc/hosts` (zostawienie NTP): `t=370520`
  - Blokada OTA: `t=327879`
  - ABI `armel` vs `armhf`: `t=373444`
  - `FBInk` / TLS 1.0 w systemowym `curl`: `t=299620`
  - `evdev` na K7 `WP63GW`: `t=374932`
  - Awaria `WinterBreak` na `90C6`/`5.12.2.2`: `t=374449`
- **Niezweryfikowane (read-only):**
  - Faktyczna dostępność `update_kindle_5.6.5.bin` na serwerze Amazon S3 (nie wykonywano żądań pobierania)
  - Załączniki MobileRead (wymagają logowania)
  - Dokładne wersje kernela Linuksa i `glibc` dla `5.6.1` vs `5.12.2.2`
