$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$script:AppRoot = $root
$script:ProxyNames = @('HTTP_PROXY', 'HTTPS_PROXY', 'ALL_PROXY', 'NO_PROXY')
$script:RunningApps = @{}
. (Join-Path $root 'ProxyCore.ps1')
$tokens = $null; $errors = $null
$ast = [System.Management.Automation.Language.Parser]::ParseFile((Join-Path $root 'ProxyManager.ps1'), [ref]$tokens, [ref]$errors)
if ($errors.Count) { throw ($errors | Out-String) }
foreach ($definition in $ast.FindAll({ param($n) $n -is [System.Management.Automation.Language.FunctionDefinitionAst] }, $false)) {
    . ([scriptblock]::Create($definition.Extent.Text))
}
[void][System.Management.Automation.Language.Parser]::ParseFile((Join-Path $root 'ProxyCore.ps1'), [ref]$tokens, [ref]$errors)
if ($errors.Count) { throw ($errors | Out-String) }
$testRoot = Join-Path $PSScriptRoot ('run-' + [guid]::NewGuid().ToString('N'))
[void](New-Item -ItemType Directory -Path $testRoot)
$script:AppsConfigPath = Join-Path $testRoot 'apps.json'
$script:BackupRoot = $testRoot
$script:passed = 0
function Assert($Condition, [string]$Message) { if (-not $Condition) { throw $Message } }
function Test([string]$Name, [scriptblock]$Body) {
    & $Body
    $script:passed++
    Write-Host "PASS $Name"
}
function Fake-State {
    @{ SchemaVersion = 2; ReadStatus = @{ WinInet = @{ Success = $true }; Git = @{ Success = $true }; Npm = @{ Success = $true } };
       WinInet = @{ ProxyEnable = 0; ProxyServer = $null; ProxyOverride = 'intranet;*.local'; AutoConfigURL = $null };
       Git = @{ HttpProxy = $null; HttpsProxy = $null }; Npm = @{ Proxy = $null; HttpsProxy = $null } }
}
try {
    Test 'valid and invalid endpoints' {
        Assert-ProxyEndpoints '127.0.0.1:7890' '[::1]:1080'
        Assert-ProxyEndpoints 'localhost:80' ''
        foreach ($endpoint in @('', 'localhost:0', 'localhost:65536', '[::::]:80', 'http://localhost:80', 'localhost:80;echo bad')) {
            $threw = $false
            try { Assert-ProxyEndpoints $endpoint '' } catch { $threw = $true }
            Assert $threw "Accepted invalid endpoint: $endpoint"
        }
    }
    Test 'proxy toggles preserve existing bypass rules' {
        $prior = [Environment]::GetEnvironmentVariable('NO_PROXY', 'Process')
        try {
            foreach ($bypass in @('.corp.test,10.0.0.0/8', '')) {
                [Environment]::SetEnvironmentVariable('NO_PROXY', $bypass, 'Process')
                foreach ($enabled in @($true, $false)) {
                    $changes = New-ProxyChanges -Scopes @('WinInet', 'UserEnvironment') -Enabled $enabled -HttpEndpoint 'localhost:80' -SocksEndpoint ''
                    Assert (-not $changes.WinInet.ContainsKey('ProxyOverride')) 'Toggle overwrites WinINET bypass rules'
                    Assert (-not $changes.ProcessEnvironment.ContainsKey('NO_PROXY')) 'Toggle overwrites an existing process bypass value'
                    if (-not $enabled) {
                        Assert (-not $changes.UserEnvironment.ContainsKey('NO_PROXY')) 'Disable deletes persistent bypass rules'
                    }
                }
            }
            Remove-Item Env:NO_PROXY -ErrorAction SilentlyContinue
            $changes = New-ProxyChanges -Scopes @('UserEnvironment') -Enabled $true -HttpEndpoint 'localhost:80' -SocksEndpoint ''
            Assert ($changes.ProcessEnvironment.NO_PROXY -eq 'localhost,127.0.0.1,::1') 'Missing bypass value did not receive a default'
        } finally {
            if ($null -eq $prior) { Remove-Item Env:NO_PROXY -ErrorAction SilentlyContinue }
            else { [Environment]::SetEnvironmentVariable('NO_PROXY', $prior, 'Process') }
        }
    }
    Test 'managed application inherits existing bypass and only defaults when absent' {
        $prior = [Environment]::GetEnvironmentVariable('NO_PROXY', 'Process')
        try {
            $app = @{ Path = 'application.exe'; Mode = 'Env'; Arguments = '--keep' }
            foreach ($bypass in @('.corp.test,10.0.0.0/8', '')) {
                [Environment]::SetEnvironmentVariable('NO_PROXY', $bypass, 'Process')
                $psi = New-ManagedAppStartInfo $app 'localhost:80' 'localhost:1080'
                Assert ($psi.EnvironmentVariables['NO_PROXY'] -ceq $bypass) 'Child process bypass overwritten'
                Assert ($psi.EnvironmentVariables['ALL_PROXY'] -eq 'socks5://localhost:1080') 'SOCKS injection changed'
                Assert ($psi.Arguments -eq '--keep') 'Existing arguments changed'
            }
            Remove-Item Env:NO_PROXY -ErrorAction SilentlyContinue
            $psi = New-ManagedAppStartInfo $app 'localhost:80' ''
            Assert ($psi.EnvironmentVariables['NO_PROXY'] -eq 'localhost,127.0.0.1,::1') 'Child missing default bypass'
            $app.Mode = 'Chromium'
            $psi = New-ManagedAppStartInfo $app 'localhost:80' ''
            Assert ($psi.Arguments -like '*--proxy-server=*') 'Chromium launch arguments changed'
        } finally {
            if ($null -eq $prior) { Remove-Item Env:NO_PROXY -ErrorAction SilentlyContinue }
            else { [Environment]::SetEnvironmentVariable('NO_PROXY', $prior, 'Process') }
        }
    }
    Test 'both WPF XAML documents remain valid XML' {
        $documents = @($ast.FindAll({ param($n)
            $n -is [System.Management.Automation.Language.StringConstantExpressionAst] -and $n.Value -like '<Window*'
        }, $true))
        Assert ($documents.Count -eq 2) 'Expected two WPF window definitions'
        foreach ($document in $documents) { $null = [xml]$document.Value }
    }
    Test 'empty, single and multiple application JSON arrays' {
        Save-ManagedApps @()
        Assert (((Get-Content $script:AppsConfigPath -Raw) -replace '\s', '') -eq '[]') 'Empty list not []'
        $app = @{ Id = 'one'; Name = 'One'; Path = 'cmd.exe'; Mode = 'Env' }
        Save-ManagedApps @($app)
        Assert ((Get-Content $script:AppsConfigPath -Raw).Trim().StartsWith('[')) 'Singleton not array'
        Assert (@(Load-ManagedApps).Count -eq 1) 'Singleton failed'
        Save-ManagedApps @($app, @{ Id = 'two'; Path = 'powershell.exe'; Mode = 'Env' })
        Assert (@(Load-ManagedApps).Count -eq 2) 'Multiple failed'
    }
    Test 'duplicate import reuses existing ID' {
        $id = Import-ManagedApp @{ Path = 'CMD.EXE'; Name = 'Duplicate' } 'Env'
        Assert ($id -eq 'one') 'Duplicate received a new ID'
        Assert (@(Load-ManagedApps).Count -eq 2) 'Duplicate persisted'
    }
    Test 'corrupt config is not silently overwritten' {
        Set-Content $script:AppsConfigPath '{broken' -Encoding UTF8
        $threw = $false
        try { Load-ManagedApps } catch { $threw = $true }
        Assert $threw 'Corruption ignored'
        Assert ((Get-Content $script:AppsConfigPath -Raw).Trim() -eq '{broken') 'Corrupt file overwritten'
    }
    Test 'legacy singleton config is readable' {
        Set-Content $script:AppsConfigPath '{"Id":"legacy","Path":"cmd.exe","Mode":"Env"}' -Encoding UTF8
        Assert (@(Load-ManagedApps)[0].Id -eq 'legacy') 'Legacy singleton rejected'
    }
    Test 'missing executable fails preflight' {
        Save-ManagedApps @(@{ Id = 'missing'; Path = 'Z:\not-a-real-program.exe'; Mode = 'Env' })
        $threw = $false
        try { Assert-ManagedAppReady 'missing' 'localhost:80' '' } catch { $threw = $true }
        Assert $threw 'Missing executable accepted'
    }
    Test 'buttons bind distinct IDs and avoid read-only PID' {
        $source = $ast.Extent.Text
        Assert ($source -notmatch '(?i)\$pid\s*=') 'Read-only PID assignment remains'
        Assert ($source -notmatch '\$curId') 'Shared loop ID remains'
        foreach ($button in @('btnStart', 'btnKill', 'btnDel')) {
            Assert ($source.Contains('$' + $button + '.Tag = $app.Id')) "Missing Tag for $button"
        }
        $click = $ast.FindAll({ param($n)
            $n -is [System.Management.Automation.Language.InvokeMemberExpressionAst] -and
            $n.Expression.Extent.Text -eq '$btnStart' -and $n.Member.Value -eq 'Add_Click'
        }, $true)[0].Arguments[0].ScriptBlock.GetScriptBlock()
        $controls = @{ txtHttpPort = @{ Text = 'localhost:80' }; txtSocksPort = @{ Text = '' }; txtFooterLog = @{ Text = '' } }
        $renderAppList = {}
        $script:clicked = @()
        function Start-ManagedApp { param($AppId) $script:clicked += $AppId; 123 }
        & $click ([pscustomobject]@{ Tag = 'first' }) $null
        & $click ([pscustomobject]@{ Tag = 'second' }) $null
        Assert (($script:clicked -join ',') -eq 'first,second') 'Buttons started the wrong apps'
    }
    Test 'external command missing, failure, timeout and output draining' {
        $r = Invoke-SafeCommand 'nonexistent-proxy-test-123.exe' @()
        Assert (-not $r.Available -and -not $r.Success) 'Missing tool not detected'
        $shell = (Get-Process -Id $PID).Path
        $r = Invoke-SafeCommand $shell @('-NoProfile', '-Command', 'exit 7')
        Assert ($r.ExitCode -eq 7 -and -not $r.Success) 'Exit code ignored'
        $r = Invoke-SafeCommand $shell @('-NoProfile', '-Command', 'Start-Sleep -Seconds 5') 100
        Assert ($r.TimedOut -and -not $r.Success) 'Timeout ignored'
        $r = Invoke-SafeCommand $shell @('-NoProfile', '-Command', '[Console]::Out.Write("x" * 100000); [Console]::Error.Write("y" * 100000)')
        Assert ($r.Success -and $r.Output.Length -eq 100000) 'Redirected streams deadlocked'
    }
    Test 'backup failure prevents all writes' {
        function Get-ProxyState { Fake-State }
        function Save-ProxyBackup { throw 'disk full' }
        function Write-ProxyScope { throw 'WRITE MUST NOT RUN' }
        $message = ''
        try { Invoke-ProxyChange @{ Git = @{ HttpProxy = 'http://localhost:80' } } } catch { $message = $_.Exception.Message }
        Assert ($message -eq 'disk full') 'Mutation ran despite backup failure'
    }
    Test 'partial failures and read-back mismatch are reported' {
        function Get-ProxyState { Fake-State }
        function Write-ProxyScope { param($Scope) if ($Scope -eq 'WinInet') { throw 'access denied' } }
        function Send-SystemBroadcasts {}
        $r = @(Invoke-ProxyChange ([ordered]@{ WinInet = @{ ProxyEnable = 1 }; Git = @{ HttpProxy = $null }; Npm = @{ Proxy = 'http://localhost:80' } }))
        Assert ($r.Count -eq 3) 'Batch stopped early'
        Assert (-not $r[0].Success -and $r[1].Success -and -not $r[2].Success) 'False success report'
        Assert ($r[2].Error -match 'mismatch') 'Missing read-back failure'
        Assert (Test-Path $r[0].Backup) 'No backup'
    }
    Test 'failed reads block writes' {
        function Get-ProxyState { $s = Fake-State; $s.ReadStatus.Git = @{ Success = $false; Error = 'unavailable' }; $s }
        function Write-ProxyScope { throw 'WRITE MUST NOT RUN' }
        function Send-SystemBroadcasts {}
        $r = @(Invoke-ProxyChange @{ Git = @{ HttpProxy = $null } })
        Assert (-not $r[0].Success -and $r[0].Error -match 'Cannot read') 'Failed read used as empty value'
    }
    Test 'Git-only undo preserves independent npm and system changes' {
        $script:fake = Fake-State
        function Get-ProxyState { $script:fake }
        function Write-ProxyScope { param($Scope, $Values) foreach ($key in (Get-FieldNames $Values)) { $script:fake.$Scope[$key] = $Values.$key } }
        function Send-SystemBroadcasts {}
        $changed = @(Invoke-ProxyChange @{ Git = @{ HttpProxy = 'http://localhost:80' } })
        Assert ($changed[0].Success) 'Git change failed'
        $saved = Get-Content $changed[0].Backup -Raw | ConvertFrom-Json
        Assert ($null -eq $saved.Npm -and $null -eq $saved.WinInet) 'Git backup contains untouched scopes'
        $script:fake.Npm.Proxy = 'http://independent-npm:80'
        $script:fake.WinInet.ProxyServer = 'independent-system:80'
        $restored = @(Restore-ProxyBackup $changed[0].Backup)
        Assert ($restored.Count -eq 1 -and $restored[0].Success) 'Git-only undo restored other scopes'
        Assert ($script:fake.Npm.Proxy -eq 'http://independent-npm:80') 'Undo overwrote independent npm setting'
        Assert ($script:fake.WinInet.ProxyServer -eq 'independent-system:80') 'Undo overwrote independent system setting'
    }
    Test 'new snapshots restore bypass values and back up current state' {
        $saved = Fake-State
        $path = Save-ProxyBackup $saved
        $script:fake = Fake-State
        $script:fake.WinInet.ProxyOverride = 'changed'
        function Get-ProxyState { $script:fake }
        function Write-ProxyScope { param($Scope, $Values) foreach ($key in (Get-FieldNames $Values)) { $script:fake.$Scope[$key] = $Values.$key } }
        function Send-SystemBroadcasts {}
        $r = @(Restore-ProxyBackup $path)
        Assert ($script:fake.WinInet.ProxyOverride -eq 'intranet;*.local') 'Bypass not restored'
        Assert (@($r | Where-Object { -not $_.Success }).Count -eq 0) 'Restore failed'
        Assert ($r[0].Backup -ne $path) 'Restore did not back up current state'
        $prior = Get-Content $r[0].Backup -Raw | ConvertFrom-Json
        Assert ($prior.WinInet.ProxyOverride -eq 'changed') 'Restore backup not pre-change'
    }
    Test 'legacy snapshots do not clear ambiguous or missing fields' {
        $path = Join-Path $testRoot 'legacy.json'
        Set-Content $path '{"WinInet":{"ProxyEnable":0,"ProxyServer":null,"ProxyOverride":"legacy-bypass"},"Git":{"HttpProxy":null}}' -Encoding UTF8
        function Invoke-ProxyChange { param($Changes) $Changes }
        $changes = Restore-ProxyBackup $path
        Assert ($changes.WinInet.ProxyOverride -eq 'legacy-bypass') 'Legacy explicit value lost'
        Assert (-not $changes.WinInet.Contains('ProxyServer')) 'Ambiguous null would clear configuration'
        Assert (-not $changes.Contains('Git')) 'Unknown legacy tool state would clear configuration'
    }
    Test 'registry write failures propagate' {
        function New-ItemProperty { throw 'access denied' }
        $message = ''
        try { Write-ProxyScope WinInet @{ ProxyEnable = 1 } } catch { $message = $_.Exception.Message }
        Assert ($message -eq 'access denied') 'Registry failure swallowed'
    }
    Test 'real Git round-trip uses an isolated global config' {
        $prior = $env:GIT_CONFIG_GLOBAL
        try {
            $env:GIT_CONFIG_GLOBAL = Join-Path $testRoot 'gitconfig'
            Write-ProxyScope Git @{ HttpProxy = @('http://localhost:80', 'http://localhost:81'); HttpsProxy = $null }
            $read = Read-ToolProxy Git
            Assert ((@($read.HttpProxy) -join ',') -eq 'http://localhost:80,http://localhost:81') 'Git multivalue round-trip failed'
            Write-ProxyScope Git @{ HttpProxy = $null }
            Assert ($null -eq (Read-ToolProxy Git).HttpProxy) 'Git deletion failed'
        } finally { $env:GIT_CONFIG_GLOBAL = $prior }
    }
    Test 'real npm round-trip reads user file rather than environment override' {
        $priorFile = $env:NPM_CONFIG_USERCONFIG
        $priorProxy = $env:NPM_CONFIG_PROXY
        try {
            $env:NPM_CONFIG_USERCONFIG = Join-Path $testRoot 'npmrc'
            $env:NPM_CONFIG_PROXY = 'http://environment-override:9999'
            Write-ProxyScope Npm @{ Proxy = 'http://localhost:80'; HttpsProxy = 'http://localhost:81' }
            $read = Read-ToolProxy Npm
            Assert ($read.Proxy -eq 'http://localhost:80') 'npm read an effective override instead of user value'
            Assert ($read.HttpsProxy -eq 'http://localhost:81') 'npm https read failed'
            Write-ProxyScope Npm @{ Proxy = $null; HttpsProxy = $null }
            Assert ($null -eq (Read-ToolProxy Npm).Proxy) 'npm deletion failed'
        } finally { $env:NPM_CONFIG_USERCONFIG = $priorFile; $env:NPM_CONFIG_PROXY = $priorProxy }
    }
    Write-Host "All $script:passed tests passed. No real proxy writes or application termination."
} finally {
    # Delete only generated files, without recursive deletion.
    Get-ChildItem -LiteralPath $testRoot -File | ForEach-Object { Remove-Item -LiteralPath $_.FullName }
    Remove-Item -LiteralPath $testRoot
}
