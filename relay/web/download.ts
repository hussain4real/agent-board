import { verifiedBytes, verifyManifest, type Download } from '../release/manifest.ts';

export async function publishedRelease() {
    const key = import.meta.env.VITE_BOARD_RELEASE_KEY;
    if (!key) return;
    const res = await fetch('/downloads/manifest.json', { redirect: 'error', cache: 'no-store' });
    if (!res.ok || !res.headers.get('content-type')?.includes('application/json'))
        throw new Error('Release manifest unavailable.');
    return verifyManifest(await res.text(), location.origin, key);
}

export async function download(file: Download, expires: number) {
    const res = await fetch('/downloads/' + file.filename, { redirect: 'error', cache: 'no-store' });
    const bytes = await verifiedBytes(res, file);
    if (Date.now() >= expires) throw new Error('Release expired.');
    const link = document.createElement('a');
    link.href = URL.createObjectURL(new Blob([bytes], { type: 'application/octet-stream' }));
    link.download = file.filename;
    link.click();
    setTimeout(() => URL.revokeObjectURL(link.href), 60_000);
}

export function command(origin: string, file?: Download) {
    if (!/^(https:\/\/[a-z0-9.-]+|http:\/\/127\.0\.0\.1:\d+)$/.test(origin)) return '';
    if (!file) return `board setup --url ${origin}`;
    const url = origin + '/downloads/' + file.filename;
    if (file.os === 'windows')
        return `& { $ErrorActionPreference='Stop'; if ([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture -ne '${file.arch === 'arm64' ? 'Arm64' : 'X64'}') { throw 'Check processor' }; $p = Join-Path $env:LOCALAPPDATA 'AgentBoard\\${file.sha256}\\board.exe'; New-Item -ItemType Directory -Force (Split-Path $p) | Out-Null; if (!(Test-Path -LiteralPath $p)) { $t = "$p.$([guid]::NewGuid()).exe"; try { Invoke-WebRequest -UseBasicParsing -MaximumRedirection 0 -Uri '${url}' -OutFile $t; if ((Get-FileHash -LiteralPath $t).Hash -ne '${file.sha256}') { throw 'Invalid download' }; Move-Item -LiteralPath $t -Destination $p } finally { if(Test-Path -LiteralPath $t){ Remove-Item -LiteralPath $t } } }; if ((Get-FileHash -LiteralPath $p).Hash -ne '${file.sha256}' -or (Get-AuthenticodeSignature -LiteralPath $p).Status -ne 'Valid') { throw 'Invalid installation' }; & $p setup --url '${origin}' }`;
    const mac = file.os === 'darwin';
    const sum = mac ? 'shasum -a 256' : 'sha256sum';
    const cpu = file.arch === 'amd64' ? 'x86_64' : mac ? 'arm64' : 'aarch64';
    return `(set -eu; umask 077; [ "$(uname -s)/$(uname -m)" = '${mac ? 'Darwin' : 'Linux'}/${cpu}' ] || { echo 'Check operating system and processor'; exit 1; }; d="$HOME/.local/share/agent-board/${file.sha256}"; mkdir -p "$d"; if [ ! -f "$d/board" ]; then t=$(mktemp "$d/.board.XXXXXX"); trap 'rm -f "$t"' EXIT; curl -q -fSs --proto '=https' '${url}' -o "$t"; echo "${file.sha256}  $t" | ${sum} -c -; chmod 700 "$t"; ln "$t" "$d/board"; fi; echo "${file.sha256}  $d/board" | ${sum} -c -; ${mac ? 'codesign -v --strict "$d/board"; ' : ''}"$d/board" setup --url '${origin}')`;
}
