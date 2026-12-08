# Configuration operations are isolated from the WPF entry point for testing.
function Invoke-SafeCommand {
    param([string]$FilePath, [string[]]$Arguments, [int]$TimeoutMs = 5000)
    $result = [ordered]@{ Success = $false; Output = ''; ExitCode = $null; TimedOut = $false; Error = ''; Available = $true }
    $process = $null
    try {
        $command = Get-Command $FilePath -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
        if (-not $command) { $result.Available = $false; throw "Tool unavailable: $FilePath" }
        $resolved = $command.Source
        # Run npm through node rather than cmd.exe, avoiding shell expansion of proxy values.
        if ([IO.Path]::GetExtension($resolved) -eq '.cmd') {
            $cli = Join-Path (Split-Path $resolved) 'node_modules\npm\bin\npm-cli.js'
            if (-not (Test-Path -LiteralPath $cli -PathType Leaf)) { throw "npm CLI not found: $cli" }
            $node = Join-Path (Split-Path $resolved) 'node.exe'
            if (-not (Test-Path -LiteralPath $node)) { $node = (Get-Command node.exe -ErrorAction Stop).Source }
            $resolved = $node
            $Arguments = @($cli) + $Arguments
        }
        $info = New-Object System.Diagnostics.ProcessStartInfo
        $info.FileName = $resolved
        $info.Arguments = (($Arguments | ForEach-Object {
            '"' + (($_ -replace '(\\*)"', '$1$1\"') -replace '(\\+)$', '$1$1') + '"'
        }) -join ' ')
        $info.UseShellExecute = $false
        $info.CreateNoWindow = $true
        $info.RedirectStandardOutput = $true
        $info.RedirectStandardError = $true
        $process = New-Object System.Diagnostics.Process
        $process.StartInfo = $info
        [void]$process.Start()
        $stdout = $process.StandardOutput.ReadToEndAsync()
        $stderr = $process.StandardError.ReadToEndAsync()
        if (-not $process.WaitForExit($TimeoutMs)) {
            $result.TimedOut = $true
            try { $process.Kill() } catch {}
            throw "Command timed out: $FilePath"
        }
        $result.ExitCode = $process.ExitCode
        if (-not $stdout.Wait(1000) -or -not $stderr.Wait(1000)) { throw 'Output capture timed out' }
        $result.Output = $stdout.Result.Trim()
        $result.Error = $stderr.Result.Trim()
        $result.Success = $process.ExitCode -eq 0
        if (-not $result.Success -and -not $result.Error) { $result.Error = "Exit code: $($result.ExitCode)" }
    } catch { $result.Error = $_.Exception.Message }
    finally { if ($process) { $process.Dispose() } }
    [pscustomobject]$result
}

function Assert-ProxyEndpoints {
    param([string]$HttpEndpoint, [string]$SocksEndpoint)
    if ([string]::IsNullOrWhiteSpace($HttpEndpoint)) { throw 'HTTP endpoint is required' }
    foreach ($endpoint in @($HttpEndpoint, $SocksEndpoint)) {
        if ($endpoint -eq $SocksEndpoint -and [string]::IsNullOrWhiteSpace($endpoint) -and $HttpEndpoint) { continue }
        if ($endpoint -notmatch '^(?:[a-zA-Z0-9](?:[a-zA-Z0-9.-]*[a-zA-Z0-9])?|\[[0-9a-fA-F:]+\]):([0-9]{1,5})$') {
            throw "Invalid proxy endpoint (host:port): $endpoint"
        }
        $portNumber = [int]$Matches[1]
        if ($portNumber -lt 1 -or $portNumber -gt 65535) { throw "Invalid proxy port: $endpoint" }
        $hostPart = $endpoint.Substring(0, $endpoint.LastIndexOf(':')).Trim('[', ']')
        if ([uri]::CheckHostName($hostPart) -eq [UriHostNameType]::Unknown) { throw "Invalid proxy host: $endpoint" }
    }
}

function Read-ToolProxy {
    param([string]$Tool)
    if ($Tool -eq 'Npm') {
        $r = Invoke-SafeCommand 'npm.cmd' @('config', 'get', 'userconfig', '--location=user')
        if (-not $r.Success) { throw $r.Error }
        $npm = (Get-Command npm.cmd -CommandType Application -ErrorAction Stop | Select-Object -First 1).Source
        $ini = Join-Path (Split-Path $npm) 'node_modules\npm\node_modules\ini'
        # npm config get proxy includes project/env/global overrides, even with location=user.
        # Parse the actual user file with npm's own INI parser to back up only what we modify.
        $code = 'const fs=require("fs"),ini=require(process.argv[1]),p=process.argv[2];const c=fs.existsSync(p)?ini.parse(fs.readFileSync(p,"utf8")):{};console.log(JSON.stringify({Proxy:c.proxy??null,HttpsProxy:c["https-proxy"]??null}));'
        $r = Invoke-SafeCommand 'node.exe' @('-e', $code, $ini, $r.Output)
        if (-not $r.Success) { throw $r.Error }
        $parsed = $r.Output | ConvertFrom-Json -ErrorAction Stop
        return @{ Proxy = $parsed.Proxy; HttpsProxy = $parsed.HttpsProxy }
    }
    $values = [ordered]@{}
    $keys = if ($Tool -eq 'Git') { @{ HttpProxy = 'http.proxy'; HttpsProxy = 'https.proxy' } } else { @{ Proxy = 'proxy'; HttpsProxy = 'https-proxy' } }
    foreach ($key in $keys.Keys) {
        $r = if ($Tool -eq 'Git') {
            Invoke-SafeCommand 'git.exe' @('config', '--global', '--get-all', $keys[$key])
        } else { Invoke-SafeCommand 'npm.cmd' @('config', 'get', $keys[$key], '--location=user') }
        if (-not $r.Available) { throw "Unavailable: $($r.Error)" }
        if (-not $r.Success -and -not ($Tool -eq 'Git' -and $r.ExitCode -eq 1 -and -not $r.Output)) { throw $r.Error }
        $values[$key] = if ($Tool -eq 'Git') { if ($r.ExitCode -eq 1) { $null } else { @($r.Output -split '\r?\n') } }
            elseif ($r.Output -in @('null', 'undefined', '')) { $null } else { $r.Output }
    }
    $values
}

function Get-ProxyState {
    param([string[]]$Scopes = @('WinInet', 'UserEnvironment', 'ProcessEnvironment', 'Git', 'Npm'))
    $state = [ordered]@{ SchemaVersion = 2; CapturedAt = (Get-Date).ToString('o'); ReadStatus = [ordered]@{} }
    foreach ($scope in $Scopes) {
        $state[$scope] = [ordered]@{}
        try {
            switch ($scope) {
                WinInet {
                    $item = Get-ItemProperty -LiteralPath $script:InternetSettings -ErrorAction Stop
                    foreach ($key in @('ProxyEnable', 'ProxyServer', 'ProxyOverride', 'AutoConfigURL')) { $state[$scope][$key] = $item.$key }
                }
                { $_ -in @('UserEnvironment', 'ProcessEnvironment') } {
                    $target = if ($scope -eq 'UserEnvironment') { 'User' } else { 'Process' }
                    foreach ($key in $script:ProxyNames) { $state[$scope][$key] = [Environment]::GetEnvironmentVariable($key, $target) }
                }
                default { $state[$scope] = Read-ToolProxy $scope }
            }
            $state.ReadStatus[$scope] = @{ Success = $true; Error = '' }
        } catch { $state.ReadStatus[$scope] = @{ Success = $false; Error = $_.Exception.Message } }
    }
    $state.ClashVerge = Get-ClashVergeInfo
    $state
}

function Save-ProxyBackup {
    param($State = (Get-ProxyState))
    [void](New-Item -ItemType Directory -Path $script:BackupRoot -Force -ErrorAction Stop)
    $path = Join-Path $script:BackupRoot ((Get-Date).ToString('yyyyMMdd-HHmmss-fff') + '-' + [guid]::NewGuid().ToString('N') + '.json')
    $State | ConvertTo-Json -Depth 10 | Set-Content -LiteralPath $path -Encoding UTF8 -ErrorAction Stop
    $check = Get-Content -LiteralPath $path -Raw -Encoding UTF8 -ErrorAction Stop | ConvertFrom-Json -ErrorAction Stop
    if ($check.SchemaVersion -ne 2) { throw 'Backup verification failed' }
    $path
}

function Get-FieldNames {
    param($Value)
    if ($Value -is [System.Collections.IDictionary]) { @($Value.Keys) } else { @($Value.PSObject.Properties.Name) }
}

function Write-ProxyScope {
    param([string]$Scope, $Values)
    foreach ($key in (Get-FieldNames $Values)) {
        $value = $Values.$key
        switch ($Scope) {
            WinInet {
                if ($key -notin @('ProxyEnable', 'ProxyServer', 'ProxyOverride', 'AutoConfigURL')) { throw "Unknown registry field: $key" }
                if ($null -eq $value) {
                    $current = Get-ItemProperty -LiteralPath $script:InternetSettings -ErrorAction Stop
                    if ($current.PSObject.Properties.Name -contains $key) { Remove-ItemProperty -LiteralPath $script:InternetSettings -Name $key -ErrorAction Stop }
                } else {
                    $type = if ($key -eq 'ProxyEnable') { 'DWord' } else { 'String' }
                    New-ItemProperty -LiteralPath $script:InternetSettings -Name $key -Value $value -PropertyType $type -Force -ErrorAction Stop | Out-Null
                }
            }
            { $_ -in @('UserEnvironment', 'ProcessEnvironment') } {
                if ($key -notin $script:ProxyNames) { throw "Unknown environment field: $key" }
                $target = if ($Scope -eq 'UserEnvironment') { 'User' } else { 'Process' }
                [Environment]::SetEnvironmentVariable($key, $value, $target)
            }
            default {
                $map = if ($Scope -eq 'Git') { @{ HttpProxy = 'http.proxy'; HttpsProxy = 'https.proxy' } } else { @{ Proxy = 'proxy'; HttpsProxy = 'https-proxy' } }
                if (-not $map.ContainsKey($key)) { throw "Unknown tool field: $key" }
                if ($Scope -eq 'Git') {
                    $r = Invoke-SafeCommand 'git.exe' @('config', '--global', '--unset-all', $map[$key])
                    if (-not $r.Success -and $r.ExitCode -ne 5) { throw $r.Error }
                    foreach ($entry in @($value)) {
                        if ($null -ne $entry) {
                            $r = Invoke-SafeCommand 'git.exe' @('config', '--global', '--add', $map[$key], [string]$entry)
                            if (-not $r.Success) { throw $r.Error }
                        }
                    }
                } else {
                    $argsList = if ($null -eq $value) { @('config', 'delete', $map[$key], '--location=user') } else { @('config', 'set', $map[$key], [string]$value, '--location=user') }
                    $r = Invoke-SafeCommand 'npm.cmd' $argsList
                    if (-not $r.Success) { throw $r.Error }
                }
            }
        }
    }
}

function Invoke-ProxyChange {
    param($Changes)
    $before = Get-ProxyState
    # Back up only touched scopes so undo cannot erase later unrelated changes.
    $snapshot = [ordered]@{ SchemaVersion = 2; CapturedAt = $before.CapturedAt; ReadStatus = [ordered]@{} }
    foreach ($scope in (Get-FieldNames $Changes)) {
        $snapshot[$scope] = $before.$scope
        $snapshot.ReadStatus[$scope] = $before.ReadStatus.$scope
    }
    # Never modify any scope unless the entire backup has reached disk.
    $backup = Save-ProxyBackup $snapshot
    foreach ($scope in (Get-FieldNames $Changes)) {
        try {
            if (-not $before.ReadStatus.$scope.Success) { throw "Cannot read original state: $($before.ReadStatus.$scope.Error)" }
            Write-ProxyScope $scope $Changes.$scope
            $after = Get-ProxyState -Scopes @($scope)
            if (-not $after.ReadStatus.$scope.Success) { throw "Read-back failed: $($after.ReadStatus.$scope.Error)" }
            foreach ($key in (Get-FieldNames $Changes.$scope)) {
                $expected = @($Changes.$scope.$key) -join "`n"
                $actual = @($after.$scope.$key) -join "`n"
                if ($expected -cne $actual) { throw "Read-back mismatch: $scope.$key" }
            }
            [pscustomobject]@{ Scope = $scope; Success = $true; Error = ''; Backup = $backup }
        } catch { [pscustomobject]@{ Scope = $scope; Success = $false; Error = $_.Exception.Message; Backup = $backup } }
    }
    Send-SystemBroadcasts
}

function New-ProxyChanges {
    param([string[]]$Scopes, [bool]$Enabled, [string]$HttpEndpoint, [string]$SocksEndpoint)
    if ($Enabled) { Assert-ProxyEndpoints $HttpEndpoint $SocksEndpoint }
    $changes = [ordered]@{}
    foreach ($scope in $Scopes) {
        $url = if ($Enabled) { "http://$HttpEndpoint" } else { $null }
        switch ($scope) {
            WinInet {
                $changes.WinInet = @{ ProxyEnable = [int]$Enabled }
                if ($Enabled) {
                    $changes.WinInet.ProxyServer = "http=$HttpEndpoint;https=$HttpEndpoint" + $(if ($SocksEndpoint) { ";socks=$SocksEndpoint" })
                    # Existing WinINET bypass rules belong to the user.
                }
            }
            UserEnvironment {
                $vals = @{ HTTP_PROXY = $url; HTTPS_PROXY = $url; ALL_PROXY = $url }
                if ($Enabled) {
                    if ($SocksEndpoint) { $vals.ALL_PROXY = "socks5://$SocksEndpoint" }
                }
                $changes.UserEnvironment = $vals.Clone()
                $changes.ProcessEnvironment = $vals.Clone()
                # User and process values may differ. Preserve both, including
                # an explicitly empty value, and never delete bypass on disable.
                if ($Enabled) {
                    if ($null -eq [Environment]::GetEnvironmentVariable('NO_PROXY', 'User')) {
                        $changes.UserEnvironment.NO_PROXY = 'localhost,127.0.0.1,::1'
                    }
                    if ($null -eq [Environment]::GetEnvironmentVariable('NO_PROXY', 'Process')) {
                        $changes.ProcessEnvironment.NO_PROXY = 'localhost,127.0.0.1,::1'
                    }
                }
            }
            Git { $changes.Git = @{ HttpProxy = $url; HttpsProxy = $url } }
            Npm { $changes.Npm = @{ Proxy = $url; HttpsProxy = $url } }
        }
    }
    $changes
}

function Restore-ProxyBackup {
    param([string]$Path)
    $saved = Get-Content -LiteralPath $Path -Raw -Encoding UTF8 -ErrorAction Stop | ConvertFrom-Json -ErrorAction Stop
    if ($saved.SchemaVersion -and $saved.SchemaVersion -ne 2) { throw 'Unsupported snapshot version' }
    $changes = [ordered]@{}
    $skipped = @()
    foreach ($scope in @('WinInet', 'UserEnvironment', 'ProcessEnvironment', 'Git', 'Npm')) {
        if (-not $saved.$scope) { continue }
        if ($saved.SchemaVersion -eq 2) {
            if (-not $saved.ReadStatus.$scope.Success) { $skipped += $scope; continue }
            $changes[$scope] = $saved.$scope
        } else {
            # Old snapshots cannot distinguish failed reads from absent values.
            $safe = [ordered]@{}
            foreach ($key in (Get-FieldNames $saved.$scope)) {
                $value = $saved.$scope.$key
                if ($null -ne $value -and [string]$value -ne '' -and -not ($scope -eq 'WinInet' -and $key -eq 'ProxyEnable' -and $value -eq 0)) { $safe[$key] = $value }
            }
            if ($safe.Count) { $changes[$scope] = $safe }
        }
    }
    if (-not $changes.Count) { throw 'Snapshot has no safely restorable fields' }
    $results = @(Invoke-ProxyChange $changes)
    $results
    foreach ($scope in $skipped) {
        [pscustomobject]@{ Scope = $scope; Success = $false; Error = 'Skipped: snapshot original read failed'; Backup = ($results | Select-Object -First 1).Backup }
    }
}

function Set-WinInetProxy {
    param([bool]$Enabled, [string]$HttpEndpoint, [string]$SocksEndpoint)
    Invoke-ProxyChange (New-ProxyChanges @('WinInet') $Enabled $HttpEndpoint $SocksEndpoint)
}
function Set-UserProxyEnvironment {
    param([bool]$Enabled, [string]$HttpEndpoint, [string]$SocksEndpoint)
    Invoke-ProxyChange (New-ProxyChanges @('UserEnvironment') $Enabled $HttpEndpoint $SocksEndpoint)
}
function Set-GitProxy {
    param([bool]$Enabled, [string]$HttpEndpoint)
    Invoke-ProxyChange (New-ProxyChanges @('Git') $Enabled $HttpEndpoint)
}
function Set-NpmProxy {
    param([bool]$Enabled, [string]$HttpEndpoint)
    Invoke-ProxyChange (New-ProxyChanges @('Npm') $Enabled $HttpEndpoint)
}
