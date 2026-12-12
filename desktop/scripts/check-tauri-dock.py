#!/usr/bin/env python3
"""Exercise actual macOS Dock Quit on one fresh isolated native fixture.

Prepare with prepare-tauri-native-check.sh busy, tray-busy, tray, or readonly first.
Only the frozen fixture launcher is used; real proxy configuration is never
written. GUI control requires the previously authorized System Events access.
"""

import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import time


def apple(script):
    result = subprocess.run(['osascript'], input=script, text=True,
                            capture_output=True, timeout=8)
    if result.returncode:
        raise RuntimeError(result.stderr.strip())
    return result.stdout.strip()


def run(manifest_path):
    manifest = json.loads(manifest_path.read_text())
    root = Path(manifest['root'])
    if manifest_path != root / 'manifest.json' or manifest['mode'] not in ('busy', 'tray-busy', 'tray', 'readonly'):
        raise ValueError('Expected a fresh readonly, busy, tray or tray-busy native fixture.')
    if (root / 'native-ready.json').exists():
        raise ValueError('This fixture was already started; prepare a new one.')
    if hashlib.sha256(Path(manifest['binary']).read_bytes()).hexdigest() != manifest['binarySHA256']:
        raise ValueError('Frozen fixture binary changed.')
    # The app name comes from the prepared Info.plist, not another user's app.
    import plistlib
    info = plistlib.loads((Path(manifest['bundle']) / 'Contents/Info.plist').read_bytes())
    if info['CFBundleIdentifier'] != manifest['bundleId']:
        raise ValueError('Fixture bundle identifier changed.')
    identifier = json.dumps(manifest['bundleId'])
    app_name = json.dumps(info['CFBundleName'])
    started = time.monotonic()
    subprocess.run([manifest['launcher']], check=True)
    for _ in range(100):
        if (root / 'native-ready.json').exists():
            break
        time.sleep(.1)
    ready = json.loads((root / 'native-ready.json').read_text())
    pid = ready['pid']

    def alive():
        try:
            os.kill(pid, 0)
            return True
        except ProcessLookupError:
            return False

    def log():
        return (root / 'native.log').read_text()

    def window_state():
        return apple('''tell application "System Events"
 tell first application process whose bundle identifier is ''' + identifier + '''
  return {unix id, count of windows, name of windows}
 end tell
end tell''')

    def dock_quit():
        # Ask Dock for its menu each time; a stale/closed menu is not an action.
        apple('''tell application "System Events"
 tell application process "Dock"
  tell UI element ''' + app_name + ''' of list 1
   perform action "AXShowMenu"
   delay 0.2
   set choices to name of menu items of menu 1
   if choices contains "退出" then
    click menu item "退出" of menu 1
   else if choices contains "Quit" then
    click menu item "Quit" of menu 1
   else
    error "No normal Dock Quit item"
   end if
  end tell
 end tell
end tell''')

    result = {'pid': pid, 'mode': manifest['mode'], 'manifest': str(manifest_path)}
    if manifest['mode'] in ('busy', 'tray-busy'):
        apple('''tell application "System Events"
 tell first application process whose bundle identifier is ''' + identifier + '''
  set frontmost to true
  keystroke "q" using command down
 end tell
end tell''')
        time.sleep(.3)
        result['cmdQBlocked'] = (alive() and 'lifecycle: exit blocked by active mutation' in log()
                                 and 'synthetic operation completed' not in log())
        apple('''tell application "System Events"
 tell first application process whose bundle identifier is ''' + identifier + '''
  click (first button of window 1 whose subrole is "AXCloseButton")
 end tell
end tell''')
        time.sleep(.3)
        result['closeBlocked'] = (alive() and 'synthetic operation completed' not in log()
                                  and '正在保存或恢复' in window_state())
        result['dockAttempts'] = []
        for _ in range(2):
            count_before = log().count('lifecycle: exit blocked by active mutation')
            dock_quit()
            time.sleep(.3)
            state = window_state() if alive() else ''
            result['dockAttempts'].append({
                'elapsedSeconds': time.monotonic() - started,
                'blocked': (alive() and 'synthetic operation completed' not in log()
                            and log().count('lifecycle: exit blocked by active mutation') > count_before
                            and '正在保存或恢复' in state),
                'windowState': state,
            })
            if not alive():
                break
        deadline = time.monotonic() + 18
        while alive() and time.monotonic() < deadline and 'synthetic operation completed' not in log():
            time.sleep(.1)
        result['completionObserved'] = 'synthetic operation completed' in log()
        time.sleep(.3)
        result['aliveAfterCompletion'] = alive()
        result['titleRestored'] = alive() and '正在保存或恢复' not in window_state()
    if alive():
        dock_quit()
    for _ in range(50):
        if not alive():
            break
        time.sleep(.1)
    result['normalDockQuitExited'] = not alive()
    exit_path = root / 'native-result.json'
    result['exitReport'] = json.loads(exit_path.read_text()) if exit_path.exists() else None
    result['fixturesUnchanged'] = all(
        hashlib.sha256(Path(name).read_bytes()).hexdigest() == fixture['sha256']
        and Path(name).stat().st_mode & 0o777 == fixture['mode']
        for name, fixture in manifest['fixtures'].items()
    )
    report = result['exitReport'] or {}
    result['passed'] = (result['normalDockQuitExited'] and result['fixturesUnchanged']
                        and report.get('realSystemUnchanged') is True
                        and report.get('realSystemReadError') is None
                        and report.get('syntheticSystem', {}).get('attempts') == 0)
    if manifest['mode'] in ('busy', 'tray-busy'):
        result['passed'] = (result['passed'] and all(result.get(key) is True for key in
                             ['cmdQBlocked', 'closeBlocked', 'completionObserved',
                              'aliveAfterCompletion', 'titleRestored'])
                            and len(result['dockAttempts']) == 2
                            and all(item['blocked'] for item in result['dockAttempts']))
    path = root / 'native-dock-result.json'
    path.write_text(json.dumps(result, ensure_ascii=False, indent=2) + '\n')
    path.chmod(0o600)
    print(json.dumps(result, ensure_ascii=False, indent=2))
    return 0 if result['passed'] else 1


if __name__ == '__main__':
    if sys.platform != 'darwin' or len(sys.argv) != 2:
        raise SystemExit('Usage on macOS: check-tauri-dock.py <fresh native manifest.json>')
    raise SystemExit(run(Path(sys.argv[1]).resolve(strict=True)))
