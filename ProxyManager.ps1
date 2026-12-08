[CmdletBinding()]
param(
    [ValidateSet('Gui', 'Status')]
    [string]$Action = 'Gui'
)

$ErrorActionPreference = 'Continue'

$script:AppRoot = if ($MyInvocation.MyCommand.Path) {
    Split-Path -Parent $MyInvocation.MyCommand.Path
} elseif ($PSScriptRoot) {
    $PSScriptRoot
} else {
    (Get-Location).Path
}

$script:BackupRoot = Join-Path $script:AppRoot 'data\backups'
$script:AppsConfigPath = Join-Path $script:AppRoot 'data\managed_apps.json'
$script:InternetSettings = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Internet Settings'
$script:ProxyNames = @('HTTP_PROXY', 'HTTPS_PROXY', 'ALL_PROXY', 'NO_PROXY')

# 内存中记录应用启动的进程信息 { id: [Process] }
$script:RunningApps = @{}

# ----------------- 底层与系统广播 -----------------
function Initialize-ProxyBroadcastType {
    if (-not ('Native.ProxyBroadcast' -as [type])) {
        try {
            Add-Type @'
using System;
using System.Runtime.InteropServices;
namespace Native {
    public static class ProxyBroadcast {
        [DllImport("user32.dll", SetLastError=true, CharSet=CharSet.Auto)]
        public static extern IntPtr SendMessageTimeout(
            IntPtr hWnd, uint Msg, UIntPtr wParam, IntPtr lParam,
            uint flags, uint timeout, out UIntPtr result);
    }
}
'@ -ErrorAction SilentlyContinue
        } catch {}
    }
}

function Send-SystemBroadcasts {
    Initialize-ProxyBroadcastType
    if ('Native.ProxyBroadcast' -as [type]) {
        try {
            $result = [UIntPtr]::Zero
            # 广播 Internet 设置变更
            [void][Native.ProxyBroadcast]::SendMessageTimeout(
                [IntPtr]0xffff, 0x001A, [UIntPtr]::Zero, [IntPtr]::Zero,
                2, 400, [ref]$result)
            
            # 广播环境变量变更
            $envPtr = [Runtime.InteropServices.Marshal]::StringToHGlobalUni('Environment')
            try {
                [void][Native.ProxyBroadcast]::SendMessageTimeout(
                    [IntPtr]0xffff, 0x001A, [UIntPtr]::Zero, $envPtr,
                    2, 400, [ref]$result)
            } finally {
                [Runtime.InteropServices.Marshal]::FreeHGlobal($envPtr)
            }
        } catch {}
    }
}

# ----------------- 极速安全外部调用 -----------------
. (Join-Path $script:AppRoot 'ProxyCore.ps1')

function Test-PortQuick {
    param([string]$Endpoint)
    if ([string]::IsNullOrWhiteSpace($Endpoint)) { return $false }
    try {
        Assert-ProxyEndpoints $Endpoint ''
        $uri = [uri]("http://$Endpoint")
        $hostName = $uri.DnsSafeHost
        $port = $uri.Port
    } catch { return $false }
    
    $client = New-Object System.Net.Sockets.TcpClient
    try {
        $ar = $client.BeginConnect($hostName, $port, $null, $null)
        if (-not $ar.AsyncWaitHandle.WaitOne(180)) { return $false }
        $client.EndConnect($ar)
        return $true
    } catch {
        return $false
    } finally {
        $client.Close()
    }
}

function Get-YamlScalar {
    param([string]$Path, [string]$Key)
    if (-not (Test-Path -LiteralPath $Path)) { return $null }
    try {
        $escapedKey = [regex]::Escape($Key)
        $match = Get-Content -LiteralPath $Path -ErrorAction SilentlyContinue |
            Select-String -Pattern "^$escapedKey\s*:\s*(.+?)\s*$" |
            Select-Object -First 1
        if ($null -eq $match) { return $null }
        return $match.Matches[0].Groups[1].Value.Trim(' ', '"', "'")
    } catch { return $null }
}

function Get-ClashVergeInfo {
    $root = Join-Path $env:APPDATA 'io.github.clash-verge-rev.clash-verge-rev'
    $coreConfig = Join-Path $root 'config.yaml'
    $vergeConfig = Join-Path $root 'verge.yaml'
    $installed = Test-Path -LiteralPath $root
    if (-not $installed) { return @{ Installed = $false } }
    return @{
        Installed = $true
        Mode = Get-YamlScalar $coreConfig 'mode'
        MixedPort = Get-YamlScalar $coreConfig 'mixed-port'
        SocksPort = Get-YamlScalar $coreConfig 'socks-port'
        TunEnabled = Get-YamlScalar $vergeConfig 'enable_tun_mode'
        SystemProxy = Get-YamlScalar $vergeConfig 'enable_system_proxy'
    }
}

# ----------------- 收集完整状态 -----------------
function Load-ManagedApps {
    if (Test-Path -LiteralPath $script:AppsConfigPath) {
        try {
            $json = Get-Content -LiteralPath $script:AppsConfigPath -Raw -Encoding UTF8 -ErrorAction Stop
            if ([string]::IsNullOrWhiteSpace($json)) { throw '应用配置文件为空。' }
            $parsed = ConvertFrom-Json $json -ErrorAction Stop
            $loaded = @($parsed)
            foreach ($item in $loaded) {
                if (-not $item.Id -or -not $item.Path -or $item.Mode -notin @('Env', 'Chromium')) { throw '应用配置字段无效。' }
            }
            return $loaded
        } catch { throw "应用配置读取失败，未覆盖原文件：$($_.Exception.Message)" }
    }
    
    # 默认内置常用应用预设
    $defaults = @(
        @{ Id = "app_cmd"; Name = "代理 CMD 终端"; Path = "cmd.exe"; Arguments = "/k echo [已注入代理配置] HTTP_PROXY 注入成功"; Mode = "Env" },
        @{ Id = "app_pwsh"; Name = "代理 PowerShell 终端"; Path = "powershell.exe"; Arguments = "-NoExit -Command `"Write-Host '[已注入代理配置] HTTP_PROXY 注入成功' -ForegroundColor Green`""; Mode = "Env" },
        @{ Id = "app_chrome"; Name = "Google Chrome (独立代理)"; Path = "C:\Program Files\Google\Chrome\Application\chrome.exe"; Arguments = ""; Mode = "Chromium" },
        @{ Id = "app_code"; Name = "VS Code (树级代理)"; Path = "$env:LOCALAPPDATA\Programs\Microsoft VS Code\Code.exe"; Arguments = ""; Mode = "Env" },
        @{ Id = "app_cursor"; Name = "Cursor AI (树级代理)"; Path = "$env:LOCALAPPDATA\Programs\cursor\Cursor.exe"; Arguments = ""; Mode = "Env" }
    )
    Save-ManagedApps $defaults
    return $defaults
}

function Save-ManagedApps {
    param($Apps)
    $dir = Split-Path -Parent $script:AppsConfigPath
    if (-not (Test-Path -LiteralPath $dir)) {
        New-Item -ItemType Directory -Path $dir -Force -ErrorAction Stop | Out-Null
    }
    $items = @($Apps | Where-Object { $null -ne $_ })
    $tempPath = $script:AppsConfigPath + '.tmp'
    try {
        ConvertTo-Json -InputObject $items -Depth 4 | Set-Content -LiteralPath $tempPath -Encoding UTF8 -ErrorAction Stop
        Move-Item -LiteralPath $tempPath -Destination $script:AppsConfigPath -Force -ErrorAction Stop
    } finally {
        if (Test-Path -LiteralPath $tempPath) { Remove-Item -LiteralPath $tempPath -ErrorAction SilentlyContinue }
    }
}

function Assert-ManagedAppReady {
    param([string]$AppId, [string]$ProxyHttp, [string]$ProxySocks)
    Assert-ProxyEndpoints $ProxyHttp $ProxySocks
    $app = Load-ManagedApps | Where-Object { $_.Id -eq $AppId } | Select-Object -First 1
    if (-not $app) { throw '未找到指定应用配置。' }
    $realPath = [Environment]::ExpandEnvironmentVariables($app.Path)
    if (-not (Test-Path -LiteralPath $realPath -PathType Leaf) -and -not (Get-Command $realPath -CommandType Application -ErrorAction SilentlyContinue)) {
        throw "目标可执行文件未找到：$realPath"
    }
    if ($app.Mode -notin @('Env', 'Chromium')) { throw '不支持的启动模式。' }
    $app
}

function Import-ManagedApp {
    param($Selected, [string]$Mode)
    $apps = @(Load-ManagedApps)
    $existing = $apps | Where-Object { $_.Path -ieq $Selected.Path } | Select-Object -First 1
    if ($existing) { return $existing.Id }
    $newId = 'app_' + [guid]::NewGuid().ToString('N')
    $apps += @{ Id = $newId; Name = $Selected.Name; Path = $Selected.Path; Arguments = ''; Mode = $Mode }
    Save-ManagedApps $apps
    $newId
}

function New-ManagedAppStartInfo {
    param($App, [string]$ProxyHttp, [string]$ProxySocks)
    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = [Environment]::ExpandEnvironmentVariables($App.Path)
    $psi.UseShellExecute = $false

    if ($app.Mode -eq 'Chromium') {
        $arg = "--proxy-server=`"http://$ProxyHttp`""
        if ($app.Arguments) { $arg = "$($app.Arguments) $arg" }
        $psi.Arguments = $arg
    } else {
        # 环境变量注入模式（具备完整的操作系统树级继承特性！）
        $psi.EnvironmentVariables['HTTP_PROXY'] = "http://$ProxyHttp"
        $psi.EnvironmentVariables['HTTPS_PROXY'] = "http://$ProxyHttp"
        $psi.EnvironmentVariables['ALL_PROXY'] = if ($ProxySocks) { "socks5://$ProxySocks" } else { "http://$ProxyHttp" }
        if (-not $psi.EnvironmentVariables.ContainsKey('NO_PROXY')) {
            $psi.EnvironmentVariables['NO_PROXY'] = 'localhost,127.0.0.1,::1'
        }
        if ($app.Arguments) { $psi.Arguments = $app.Arguments }
    }
    $psi
}

function Start-ManagedApp {
    param([string]$AppId, [string]$ProxyHttp, [string]$ProxySocks)
    $app = Assert-ManagedAppReady $AppId $ProxyHttp $ProxySocks
    $psi = New-ManagedAppStartInfo $app $ProxyHttp $ProxySocks
    $proc = [System.Diagnostics.Process]::Start($psi)
    if ($proc) {
        $script:RunningApps[$AppId] = $proc
        return $proc.Id
    }
    throw '未能创建应用进程。'
}

function Stop-ManagedAppTree {
    param([string]$AppId)
    if ($script:RunningApps.ContainsKey($AppId)) {
        $proc = $script:RunningApps[$AppId]
        if ($proc -and -not $proc.HasExited) {
            $result = Invoke-SafeCommand 'taskkill.exe' @('/F', '/T', '/PID', [string]$proc.Id)
            if (-not $result.Success) { throw "结束进程失败：$($result.Error)" }
        }
        $script:RunningApps.Remove($AppId)
        return $true
    }
    return $false
}

function Get-AppRunningStatus {
    param([string]$AppId)
    if ($script:RunningApps.ContainsKey($AppId)) {
        $proc = $script:RunningApps[$AppId]
        if ($proc -and -not $proc.HasExited) {
            return @{ Running = $true; Pid = $proc.Id }
        } else {
            $script:RunningApps.Remove($AppId)
        }
    }
    return @{ Running = $false; Pid = $null }
}

# ----------------- 扫描系统正在运行的桌面应用 (支持进程树聚类与归类) -----------------
function Get-RunningDesktopApps {
    # 过滤掉系统底层宿主与服务（让用户第一眼只看到真实软件）
    $systemIgnore = @(
        'system', 'idle', 'smss', 'csrss', 'wininit', 'services', 'lsass',
        'backgroundtaskhost', 'runtimebroker', 'svchost', 'searchhost',
        'startmenuexperiencehost', 'shellexperiencehost', 'conhost',
        'smartscreen', 'sihost', 'explorer', 'dwm', 'taskhostw', 'ctfmon',
        'powershell', 'pwsh', 'wmiapsrv', 'spoolsv', 'fontdrvhost', 'securityhealthservice',
        'gamebarftserver', 'audiodg', 'msedgeupdate', 'googleupdate'
    )
    
    $rawProcs = Get-Process -ErrorAction SilentlyContinue | Where-Object {
        $_.Path -and ($systemIgnore -notcontains $_.ProcessName.ToLower())
    }

    # 按照可执行文件规范化目录与进程主干进行智能归类 (把同一个应用的全部子进程打包为一棵树)
    $groups = $rawProcs | Group-Object -Property {
        $dir = Split-Path -Parent $_.Path
        "$($_.ProcessName.ToLower())|$dir"
    }

    $treeList = New-Object System.Collections.Generic.List[object]

    foreach ($g in $groups) {
        # 寻找主窗口代表（优先有桌面窗口标题的进程）
        $mainProc = $g.Group | Where-Object { $_.MainWindowHandle -ne 0 -and -not [string]::IsNullOrWhiteSpace($_.MainWindowTitle) } | Select-Object -First 1
        if (-not $mainProc) { $mainProc = $g.Group[0] }

        $title = $mainProc.MainWindowTitle
        $desc = $mainProc.Description
        if ([string]::IsNullOrWhiteSpace($desc)) { $desc = $mainProc.ProcessName }

        $pids = $g.Group | ForEach-Object { $_.Id }
        $count = $g.Count

        $treeSummary = if ($count -gt 1) {
            "🌳 应用进程组包含 $count 个进程实例 (主 PID: $($mainProc.Id) + $($count - 1) 个其他实例)"
        } else {
            "PID: $($mainProc.Id) (单进程实例)"
        }

        $allPidsDisplay = "关联进程 PID: " + ($pids -join ', ')

        $treeList.Add([PSCustomObject]@{
            Name               = $desc
            ProcessName        = $mainProc.ProcessName
            Path               = $mainProc.Path
            MainPid            = $mainProc.Id
            AllPids            = $pids
            Count              = $count
            HasWindow          = [bool]($mainProc.MainWindowHandle -ne 0 -and -not [string]::IsNullOrWhiteSpace($title))
            WindowTitle        = $title
            WindowTitleDisplay = if (-not [string]::IsNullOrWhiteSpace($title) -and $title -ne $desc) { "[$title]" } else { "" }
            TreeSummary        = $treeSummary
            AllPidsDisplay     = $allPidsDisplay
        })
    }

    # 排序：有桌面窗口的排在最前，其次按应用进程组规模（多子进程）倒序，再次按应用名称排序
    return ($treeList | Sort-Object -Property @{ Expression = { -not $_.HasWindow } }, @{ Expression = { $_.Count }; Descending = $true }, @{ Expression = { $_.Name } })
}

# ----------------- 运行中应用选择面板 (现代 Fluent 应用进程组版) -----------------
function Show-RunningAppPicker {
    param($OwnerWindow)

    [xml]$pickerXaml = @'
<Window xmlns="http://schemas.microsoft.com/winfx/2006/xaml/presentation"
        xmlns:x="http://schemas.microsoft.com/winfx/2006/xaml"
        Title="从正在运行的软件中快速点选 (已按应用进程组归类)" Height="620" Width="860" MinHeight="500" MinWidth="720"
        WindowStartupLocation="CenterOwner"
        Background="#121214" Foreground="#E4E4E7"
        FontFamily="Segoe UI, Microsoft YaHei UI">
    <Window.Resources>
        <Style TargetType="Button">
            <Setter Property="Background" Value="#27272A" />
            <Setter Property="Foreground" Value="#F4F4F5" />
            <Setter Property="BorderBrush" Value="#3F3F46" />
            <Setter Property="BorderThickness" Value="1" />
            <Setter Property="Padding" Value="12,6" />
            <Setter Property="Cursor" Value="Hand" />
            <Setter Property="Template">
                <Setter.Value>
                    <ControlTemplate TargetType="Button">
                        <Border x:Name="border" Background="{TemplateBinding Background}" BorderBrush="{TemplateBinding BorderBrush}" BorderThickness="{TemplateBinding BorderThickness}" CornerRadius="6">
                            <ContentPresenter HorizontalAlignment="Center" VerticalAlignment="Center" Margin="{TemplateBinding Padding}" />
                        </Border>
                        <ControlTemplate.Triggers>
                            <Trigger Property="IsMouseOver" Value="True">
                                <Setter TargetName="border" Property="Background" Value="#3F3F46" />
                            </Trigger>
                        </ControlTemplate.Triggers>
                    </ControlTemplate>
                </Setter.Value>
            </Setter>
        </Style>

        <Style x:Key="PickPrimaryBtn" TargetType="Button" BasedOn="{StaticResource {x:Type Button}}">
            <Setter Property="Background" Value="#16A34A" />
            <Setter Property="BorderBrush" Value="#22C55E" />
            <Setter Property="FontWeight" Value="SemiBold" />
            <Setter Property="Template">
                <Setter.Value>
                    <ControlTemplate TargetType="Button">
                        <Border x:Name="border" Background="{TemplateBinding Background}" BorderBrush="{TemplateBinding BorderBrush}" BorderThickness="{TemplateBinding BorderThickness}" CornerRadius="6">
                            <ContentPresenter HorizontalAlignment="Center" VerticalAlignment="Center" Margin="{TemplateBinding Padding}" />
                        </Border>
                        <ControlTemplate.Triggers>
                            <Trigger Property="IsMouseOver" Value="True">
                                <Setter TargetName="border" Property="Background" Value="#15803D" />
                            </Trigger>
                        </ControlTemplate.Triggers>
                    </ControlTemplate>
                </Setter.Value>
            </Setter>
        </Style>

        <!-- ListBoxItem 现代化高亮卡片样式 -->
        <Style TargetType="ListBoxItem">
            <Setter Property="Background" Value="Transparent" />
            <Setter Property="Padding" Value="0" />
            <Setter Property="Margin" Value="0,0,0,8" />
            <Setter Property="Template">
                <Setter.Value>
                    <ControlTemplate TargetType="ListBoxItem">
                        <Border x:Name="itemCard" Background="#18181F" BorderBrush="#27272A" BorderThickness="1" CornerRadius="8" Padding="14,10" SnapsToDevicePixels="True">
                            <ContentPresenter />
                        </Border>
                        <ControlTemplate.Triggers>
                            <Trigger Property="IsMouseOver" Value="True">
                                <Setter TargetName="itemCard" Property="Background" Value="#22222E" />
                                <Setter TargetName="itemCard" Property="BorderBrush" Value="#3B82F6" />
                            </Trigger>
                            <Trigger Property="IsSelected" Value="True">
                                <Setter TargetName="itemCard" Property="Background" Value="#1E293B" />
                                <Setter TargetName="itemCard" Property="BorderBrush" Value="#38BDF8" />
                                <Setter TargetName="itemCard" Property="BorderThickness" Value="1.5" />
                            </Trigger>
                        </ControlTemplate.Triggers>
                    </ControlTemplate>
                </Setter.Value>
            </Setter>
        </Style>
    </Window.Resources>

    <Grid Margin="18">
        <Grid.RowDefinitions>
            <RowDefinition Height="Auto" /> <!-- Header -->
            <RowDefinition Height="Auto" /> <!-- Search -->
            <RowDefinition Height="*" />    <!-- List -->
            <RowDefinition Height="Auto" /> <!-- Footer Actions -->
        </Grid.RowDefinitions>

        <!-- 0. Header -->
        <DockPanel Grid.Row="0" Margin="0,0,0,12">
            <StackPanel Orientation="Vertical">
                <StackPanel Orientation="Horizontal" VerticalAlignment="Center">
                    <TextBlock Text="⚡ 正在运行的应用程序" FontSize="17" FontWeight="Bold" Foreground="#FFFFFF" />
                    <Border Background="#064E3B" CornerRadius="4" Padding="6,2" Margin="10,0,0,0">
                        <TextBlock Text="已按应用应用进程组智能归类" FontSize="11" Foreground="#34D399" FontWeight="SemiBold" />
                    </Border>
                </StackPanel>
                <TextBlock Text="自动合并同一应用的多进程实例（例如一个软件包含主进程与工作子进程），支持一键树级代理重启" FontSize="11" Foreground="#71717A" Margin="0,4,0,0" />
            </StackPanel>
            <Button x:Name="btnRefreshPicker" Content="🔄 刷新列表" HorizontalAlignment="Right" Padding="10,5" />
        </DockPanel>

        <!-- 1. 清晰的高对比度搜索条 -->
        <Border Grid.Row="1" Background="#18181B" BorderBrush="#3F3F46" BorderThickness="1" CornerRadius="8" Padding="10,6" Margin="0,0,0,12">
            <Grid>
                <Grid.ColumnDefinitions>
                    <ColumnDefinition Width="Auto" />
                    <ColumnDefinition Width="*" />
                </Grid.ColumnDefinitions>
                <TextBlock Text="🔍" FontSize="14" VerticalAlignment="Center" Margin="0,0,8,0" />
                <TextBox x:Name="txtSearchApp" Grid.Column="1" Height="30" VerticalContentAlignment="Center" Background="Transparent" Foreground="#FFFFFF" BorderThickness="0" FontSize="13" ToolTip="输入应用名称、窗口标题或进程名进行搜索..." />
            </Grid>
        </Border>

        <!-- 2. 应用进程组列表容器 -->
        <Border Grid.Row="2" Background="#0E0E10" BorderBrush="#27272A" BorderThickness="1" CornerRadius="8" Padding="8">
            <ListBox x:Name="lstRunningApps" Background="Transparent" BorderThickness="0" Foreground="#FFFFFF" ScrollViewer.HorizontalScrollBarVisibility="Disabled">
                <ListBox.ItemTemplate>
                    <DataTemplate>
                        <Grid>
                            <Grid.RowDefinitions>
                                <RowDefinition Height="Auto" />
                                <RowDefinition Height="Auto" />
                                <RowDefinition Height="Auto" />
                            </Grid.RowDefinitions>
                            <Grid.ColumnDefinitions>
                                <ColumnDefinition Width="*" />
                                <ColumnDefinition Width="Auto" />
                            </Grid.ColumnDefinitions>

                            <!-- 第一行：主名称与窗口标题 -->
                            <StackPanel Grid.Row="0" Grid.Column="0" Orientation="Horizontal" VerticalAlignment="Center">
                                <TextBlock Text="{Binding Name}" FontWeight="Bold" FontSize="14" Foreground="#FFFFFF" />
                                <TextBlock Text="{Binding WindowTitleDisplay}" FontSize="12" Foreground="#38BDF8" Margin="10,0,0,0" VerticalAlignment="Center" TextTrimming="CharacterEllipsis" />
                            </StackPanel>

                            <!-- 第一行右侧：应用进程组规模胶囊徽章 -->
                            <Border Grid.Row="0" Grid.Column="1" Background="#064E3B" CornerRadius="10" Padding="8,2">
                                <TextBlock Text="{Binding TreeSummary}" FontSize="11" Foreground="#34D399" FontWeight="SemiBold" />
                            </Border>

                            <!-- 第二行：关联 PID 明细展示 -->
                            <TextBlock Grid.Row="1" Grid.Column="0" Grid.ColumnSpan="2" Text="{Binding AllPidsDisplay}" FontSize="11" Foreground="#94A3B8" Margin="0,5,0,0" />

                            <!-- 第三行：可执行文件完整路径 (调高亮度，字字清晰) -->
                            <TextBlock Grid.Row="2" Grid.Column="0" Grid.ColumnSpan="2" Text="{Binding Path}" FontSize="11" Foreground="#CBD5E1" Margin="0,3,0,0" TextTrimming="CharacterEllipsis" />
                        </Grid>
                    </DataTemplate>
                </ListBox.ItemTemplate>
            </ListBox>
        </Border>

        <!-- 3. 底部操作按钮 -->
        <DockPanel Grid.Row="3" Margin="0,14,0,0">
            <TextBlock x:Name="txtSelectedAppTip" Text="请在列表中选择一个软件" Foreground="#A1A1AA" VerticalAlignment="Center" FontSize="12" />
            <StackPanel Orientation="Horizontal" HorizontalAlignment="Right">
                <Button x:Name="btnRestartWithProxy" Style="{StaticResource PickPrimaryBtn}" Content="🚀 杀掉该应用进程组并以此代理重启" Margin="0,0,8,0" Padding="14,6" ToolTip="终止属于该应用进程组的所有进程实例，并以当前代理重新唤起！" />
                <Button x:Name="btnApplySelected" Content="➕ 仅填入并加入列表" Margin="0,0,8,0" Padding="12,6" />
                <Button x:Name="btnCancelPicker" Content="取消" Padding="12,6" />
            </StackPanel>
        </DockPanel>
    </Grid>
</Window>
'@

    $pickerReader = New-Object System.Xml.XmlNodeReader $pickerXaml
    $pickerWindow = [Windows.Markup.XamlReader]::Load($pickerReader)
    $pickerWindow.Owner = $OwnerWindow

    $pControls = @{}
    foreach ($n in @('btnRefreshPicker', 'txtSearchApp', 'lstRunningApps', 'txtSelectedAppTip', 'btnRestartWithProxy', 'btnApplySelected', 'btnCancelPicker')) {
        $pControls[$n] = $pickerWindow.FindName($n)
    }

    $script:AllRunningList = @()

    $loadRunningData = {
        $raw = Get-RunningDesktopApps
        $script:AllRunningList = $raw
        & $filterRunningData
    }

    $filterRunningData = {
        $kw = $pControls['txtSearchApp'].Text.Trim().ToLower()
        $filtered = if ([string]::IsNullOrWhiteSpace($kw)) {
            $script:AllRunningList
        } else {
            $script:AllRunningList | Where-Object {
                $_.Name.ToLower().Contains($kw) -or $_.ProcessName.ToLower().Contains($kw) -or $_.WindowTitle.ToLower().Contains($kw) -or $_.Path.ToLower().Contains($kw)
            }
        }
        $pControls['lstRunningApps'].ItemsSource = $filtered
        if ($filtered.Count -gt 0) {
            $pControls['lstRunningApps'].SelectedIndex = 0
        }
    }

    $pControls['btnRefreshPicker'].Add_Click({ & $loadRunningData })
    $pControls['txtSearchApp'].Add_TextChanged({ & $filterRunningData })

    $pControls['lstRunningApps'].Add_SelectionChanged({
        $sel = $pControls['lstRunningApps'].SelectedItem
        if ($sel) {
            $pControls['txtSelectedAppTip'].Text = "已选择: $($sel.Name) ($($sel.Count) 个关联进程实例)"
        } else {
            $pControls['txtSelectedAppTip'].Text = "请在列表中选择一个软件"
        }
    })

    $pickerResult = @{ Action = 'Cancel'; Selected = $null }

    $pControls['btnApplySelected'].Add_Click({
        $sel = $pControls['lstRunningApps'].SelectedItem
        if ($null -eq $sel) {
            [System.Windows.MessageBox]::Show("请先在列表中点击选择一个软件！", "提示", "OK", "Warning") | Out-Null
            return
        }
        $pickerResult['Action'] = 'Apply'
        $pickerResult['Selected'] = $sel
        $pickerWindow.Close()
    })

    $pControls['btnRestartWithProxy'].Add_Click({
        $sel = $pControls['lstRunningApps'].SelectedItem
        if ($null -eq $sel) {
            [System.Windows.MessageBox]::Show("请先在列表中点击选择一个软件！", "提示", "OK", "Warning") | Out-Null
            return
        }
        $ans = [System.Windows.MessageBox]::Show("将强力终止属于 [$($sel.Name)] 应用进程组的全部 $($sel.Count) 个关联进程实例，并以代理模式重新启动它！`n`n请确保该软件内有未保存的数据已先保存，是否继续？", "确认强制重启", "YesNo", "Question")
        if ($ans -eq 'Yes') {
            $pickerResult['Action'] = 'RestartWithProxy'
            $pickerResult['Selected'] = $sel
            $pickerWindow.Close()
        }
    })

    $pControls['btnCancelPicker'].Add_Click({
        $pickerWindow.Close()
    })

    $pickerWindow.Add_ContentRendered({
        & $loadRunningData
    })

    [void]$pickerWindow.ShowDialog()
    return $pickerResult
}

function Format-ProxyStateText {
    param($State)
    $lines = New-Object System.Collections.Generic.List[string]
    $labels = [ordered]@{ WinInet = 'Windows 系统代理'; UserEnvironment = '持久化用户环境变量'; Git = 'Git 全局代理'; Npm = 'npm 用户代理' }
    foreach ($scope in $labels.Keys) {
        $lines.Add("=== $($labels[$scope]) ===")
        if (-not $State.ReadStatus.$scope.Success) {
            $lines.Add("  读取失败 / 不可用: $($State.ReadStatus.$scope.Error)")
        } else {
            foreach ($key in (Get-FieldNames $State.$scope)) {
                $value = $State.$scope.$key
                $display = if ($null -eq $value -or [string]$value -eq '') { '未配置' } else { @($value) -join ', ' }
                $lines.Add("  $key : $display")
            }
        }
        $lines.Add('')
    }
    return $lines -join "`r`n"
}

# ----------------- 现代 WPF 界面 -----------------
function Show-ModernWpfManager {
    Add-Type -AssemblyName PresentationFramework, PresentationCore, WindowsBase, System.Drawing, System.Windows.Forms

    [xml]$xaml = @'
<Window xmlns="http://schemas.microsoft.com/winfx/2006/xaml/presentation"
        xmlns:x="http://schemas.microsoft.com/winfx/2006/xaml"
        Title="代理管理控制台 (Proxy Studio)" Height="860" Width="1060" MinHeight="760" MinWidth="960"
        WindowStartupLocation="CenterScreen"
        Background="#121214" Foreground="#E4E4E7"
        FontFamily="Segoe UI, Microsoft YaHei UI">
    <Window.Resources>
        <!-- 基础按钮 -->
        <Style TargetType="Button">
            <Setter Property="Background" Value="#27272A" />
            <Setter Property="Foreground" Value="#F4F4F5" />
            <Setter Property="BorderBrush" Value="#3F3F46" />
            <Setter Property="BorderThickness" Value="1" />
            <Setter Property="Padding" Value="10,5" />
            <Setter Property="Cursor" Value="Hand" />
            <Setter Property="Template">
                <Setter.Value>
                    <ControlTemplate TargetType="Button">
                        <Border x:Name="border" Background="{TemplateBinding Background}" BorderBrush="{TemplateBinding BorderBrush}" BorderThickness="{TemplateBinding BorderThickness}" CornerRadius="6" SnapsToDevicePixels="True">
                            <ContentPresenter HorizontalAlignment="Center" VerticalAlignment="Center" Margin="{TemplateBinding Padding}" />
                        </Border>
                        <ControlTemplate.Triggers>
                            <Trigger Property="IsMouseOver" Value="True">
                                <Setter TargetName="border" Property="Background" Value="#3F3F46" />
                                <Setter TargetName="border" Property="BorderBrush" Value="#52525B" />
                            </Trigger>
                            <Trigger Property="IsPressed" Value="True">
                                <Setter TargetName="border" Property="Background" Value="#18181B" />
                            </Trigger>
                        </ControlTemplate.Triggers>
                    </ControlTemplate>
                </Setter.Value>
            </Setter>
        </Style>

        <!-- 主操作突出按钮 -->
        <Style x:Key="PrimaryButton" TargetType="Button" BasedOn="{StaticResource {x:Type Button}}">
            <Setter Property="Background" Value="#16A34A" />
            <Setter Property="BorderBrush" Value="#22C55E" />
            <Setter Property="FontWeight" Value="SemiBold" />
            <Setter Property="Template">
                <Setter.Value>
                    <ControlTemplate TargetType="Button">
                        <Border x:Name="border" Background="{TemplateBinding Background}" BorderBrush="{TemplateBinding BorderBrush}" BorderThickness="{TemplateBinding BorderThickness}" CornerRadius="6">
                            <ContentPresenter HorizontalAlignment="Center" VerticalAlignment="Center" Margin="{TemplateBinding Padding}" />
                        </Border>
                        <ControlTemplate.Triggers>
                            <Trigger Property="IsMouseOver" Value="True">
                                <Setter TargetName="border" Property="Background" Value="#15803D" />
                            </Trigger>
                        </ControlTemplate.Triggers>
                    </ControlTemplate>
                </Setter.Value>
            </Setter>
        </Style>

        <Style x:Key="DangerButton" TargetType="Button" BasedOn="{StaticResource {x:Type Button}}">
            <Setter Property="Background" Value="#DC2626" />
            <Setter Property="BorderBrush" Value="#EF4444" />
            <Setter Property="FontWeight" Value="SemiBold" />
            <Setter Property="Template">
                <Setter.Value>
                    <ControlTemplate TargetType="Button">
                        <Border x:Name="border" Background="{TemplateBinding Background}" BorderBrush="{TemplateBinding BorderBrush}" BorderThickness="{TemplateBinding BorderThickness}" CornerRadius="6">
                            <ContentPresenter HorizontalAlignment="Center" VerticalAlignment="Center" Margin="{TemplateBinding Padding}" />
                        </Border>
                        <ControlTemplate.Triggers>
                            <Trigger Property="IsMouseOver" Value="True">
                                <Setter TargetName="border" Property="Background" Value="#B91C1C" />
                            </Trigger>
                        </ControlTemplate.Triggers>
                    </ControlTemplate>
                </Setter.Value>
            </Setter>
        </Style>

        <!-- 输入框样式 (清晰边框与聚焦效果) -->
        <Style TargetType="TextBox">
            <Setter Property="Background" Value="#27272A" />
            <Setter Property="Foreground" Value="#FAFAFA" />
            <Setter Property="BorderBrush" Value="#52525B" />
            <Setter Property="BorderThickness" Value="1" />
            <Setter Property="Padding" Value="8,5" />
            <Setter Property="VerticalContentAlignment" Value="Center" />
            <Setter Property="Template">
                <Setter.Value>
                    <ControlTemplate TargetType="TextBox">
                        <Border x:Name="border" Background="{TemplateBinding Background}" BorderBrush="{TemplateBinding BorderBrush}" BorderThickness="{TemplateBinding BorderThickness}" CornerRadius="6" SnapsToDevicePixels="True">
                            <ScrollViewer x:Name="PART_ContentHost" Focusable="false" HorizontalScrollBarVisibility="Hidden" VerticalScrollBarVisibility="Hidden" VerticalAlignment="Center" Margin="{TemplateBinding Padding}" />
                        </Border>
                        <ControlTemplate.Triggers>
                            <Trigger Property="IsMouseOver" Value="True">
                                <Setter TargetName="border" Property="BorderBrush" Value="#94A3B8" />
                            </Trigger>
                            <Trigger Property="IsFocused" Value="True">
                                <Setter TargetName="border" Property="BorderBrush" Value="#38BDF8" />
                                <Setter TargetName="border" Property="Background" Value="#1E1E24" />
                            </Trigger>
                        </ControlTemplate.Triggers>
                    </ControlTemplate>
                </Setter.Value>
            </Setter>
        </Style>

        <!-- 下拉框彻底暗黑主题 (彻底重构模板，杜绝 Windows 默认白底白字) -->
        <Style TargetType="ComboBox">
            <Setter Property="Background" Value="#27272A" />
            <Setter Property="Foreground" Value="#FFFFFF" />
            <Setter Property="BorderBrush" Value="#52525B" />
            <Setter Property="BorderThickness" Value="1" />
            <Setter Property="Height" Value="32" />
            <Setter Property="Template">
                <Setter.Value>
                    <ControlTemplate TargetType="ComboBox">
                        <Grid>
                            <ToggleButton Name="ToggleButton" Background="{TemplateBinding Background}" BorderBrush="{TemplateBinding BorderBrush}" BorderThickness="{TemplateBinding BorderThickness}" Focusable="false" IsChecked="{Binding Path=IsDropDownOpen, Mode=TwoWay, RelativeSource={RelativeSource TemplatedParent}}" ClickMode="Press">
                                <ToggleButton.Template>
                                    <ControlTemplate TargetType="ToggleButton">
                                        <Border x:Name="btnBorder" Background="{TemplateBinding Background}" BorderBrush="{TemplateBinding BorderBrush}" BorderThickness="{TemplateBinding BorderThickness}" CornerRadius="6">
                                            <Grid>
                                                <Grid.ColumnDefinitions>
                                                    <ColumnDefinition Width="*" />
                                                    <ColumnDefinition Width="26" />
                                                </Grid.ColumnDefinitions>
                                                <Path Grid.Column="1" HorizontalAlignment="Center" VerticalAlignment="Center" Data="M 0 0 L 4 4 L 8 0 Z" Fill="#A1A1AA" />
                                            </Grid>
                                        </Border>
                                        <ControlTemplate.Triggers>
                                            <Trigger Property="IsMouseOver" Value="True">
                                                <Setter TargetName="btnBorder" Property="Background" Value="#3F3F46" />
                                                <Setter TargetName="btnBorder" Property="BorderBrush" Value="#71717A" />
                                            </Trigger>
                                        </ControlTemplate.Triggers>
                                    </ControlTemplate>
                                </ToggleButton.Template>
                            </ToggleButton>
                            <ContentPresenter Name="ContentSite" IsHitTestVisible="False" Content="{TemplateBinding SelectionBoxItem}" ContentTemplate="{TemplateBinding SelectionBoxItemTemplate}" ContentTemplateSelector="{TemplateBinding ItemTemplateSelector}" Margin="10,0,26,0" VerticalAlignment="Center" HorizontalAlignment="Left">
                                <ContentPresenter.Resources>
                                    <Style TargetType="TextBlock">
                                        <Setter Property="Foreground" Value="#FFFFFF" />
                                        <Setter Property="FontWeight" Value="SemiBold" />
                                    </Style>
                                </ContentPresenter.Resources>
                            </ContentPresenter>
                            <Popup Name="Popup" Placement="Bottom" IsOpen="{TemplateBinding IsDropDownOpen}" AllowsTransparency="True" Focusable="False" PopupAnimation="Slide">
                                <Grid Name="DropDown" SnapsToDevicePixels="True" MinWidth="{TemplateBinding ActualWidth}" MaxHeight="{TemplateBinding MaxDropDownHeight}">
                                    <Border Background="#27272A" BorderBrush="#3F3F46" BorderThickness="1" CornerRadius="6" Margin="0,3,0,0">
                                        <ScrollViewer SnapsToDevicePixels="True">
                                            <StackPanel IsItemsHost="True" KeyboardNavigation.DirectionalNavigation="Contained" />
                                        </ScrollViewer>
                                    </Border>
                                </Grid>
                            </Popup>
                        </Grid>
                    </ControlTemplate>
                </Setter.Value>
            </Setter>
        </Style>

        <Style TargetType="ComboBoxItem">
            <Setter Property="Background" Value="#27272A" />
            <Setter Property="Foreground" Value="#FFFFFF" />
            <Setter Property="Padding" Value="10,7" />
            <Setter Property="Cursor" Value="Hand" />
            <Setter Property="Template">
                <Setter.Value>
                    <ControlTemplate TargetType="ComboBoxItem">
                        <Border x:Name="itemBorder" Background="{TemplateBinding Background}" Padding="{TemplateBinding Padding}">
                            <ContentPresenter VerticalAlignment="Center" />
                        </Border>
                        <ControlTemplate.Triggers>
                            <Trigger Property="IsMouseOver" Value="True">
                                <Setter TargetName="itemBorder" Property="Background" Value="#3F3F46" />
                            </Trigger>
                            <Trigger Property="IsSelected" Value="True">
                                <Setter TargetName="itemBorder" Property="Background" Value="#2563EB" />
                            </Trigger>
                        </ControlTemplate.Triggers>
                    </ControlTemplate>
                </Setter.Value>
            </Setter>
        </Style>
    </Window.Resources>

    <ScrollViewer VerticalScrollBarVisibility="Auto" HorizontalScrollBarVisibility="Disabled">
        <Grid Margin="20">
            <Grid.RowDefinitions>
                <RowDefinition Height="Auto" /> <!-- 0: Header -->
                <RowDefinition Height="Auto" /> <!-- 1: Global Toolbar -->
                <RowDefinition Height="Auto" /> <!-- 2: 4 Core Cards Area -->
                <RowDefinition Height="Auto" /> <!-- 3: Managed Apps List & Tree Center -->
                <RowDefinition Height="Auto" /> <!-- 4: Footer -->
            </Grid.RowDefinitions>

            <!-- 0. Header 标题行 -->
            <Grid Grid.Row="0" Margin="0,0,0,16">
                <Grid.ColumnDefinitions>
                    <ColumnDefinition Width="*" />
                    <ColumnDefinition Width="Auto" />
                </Grid.ColumnDefinitions>
                <StackPanel Orientation="Vertical">
                    <StackPanel Orientation="Horizontal" VerticalAlignment="Center">
                        <TextBlock Text="🛡️" FontSize="24" Margin="0,0,10,0" VerticalAlignment="Center" />
                        <TextBlock Text="代理管理控制台" FontSize="22" FontWeight="Bold" Foreground="#FFFFFF" VerticalAlignment="Center" />
                        <Border Margin="12,0,0,0" Background="#27272A" CornerRadius="4" Padding="7,2">
                            <TextBlock Text="v2.1 进程树与应用中心" FontSize="11" Foreground="#38BDF8" FontWeight="SemiBold" />
                        </Border>
                    </StackPanel>
                    <TextBlock Text="分层管理 Windows、用户环境变量、Git 与 npm，支持单应用代理与应用进程管理" FontSize="12" Foreground="#71717A" Margin="34,4,0,0" />
                </StackPanel>

                <!-- 端口在线状态指示 -->
                <Border Grid.Column="1" x:Name="badgePortStatus" Background="#1E1E24" BorderBrush="#3F3F46" BorderThickness="1" CornerRadius="20" Padding="14,6" VerticalAlignment="Center">
                    <StackPanel Orientation="Horizontal" VerticalAlignment="Center">
                        <Ellipse x:Name="dotHttpPort" Width="9" Height="9" Fill="#71717A" Margin="0,0,8,0" />
                        <TextBlock x:Name="txtPortSummary" Text="正在探测端口..." FontSize="12" Foreground="#D4D4D8" FontWeight="SemiBold" />
                    </StackPanel>
                </Border>
            </Grid>

            <!-- 1. Global Toolbar 双层自适应工具栏 (彻底解决挤压与重叠) -->
            <Border Grid.Row="1" Background="#18181B" BorderBrush="#27272A" BorderThickness="1" CornerRadius="8" Padding="14" Margin="0,0,0,16">
                <Grid>
                    <Grid.RowDefinitions>
                        <RowDefinition Height="Auto" />
                        <RowDefinition Height="Auto" />
                    </Grid.RowDefinitions>

                    <!-- 第一行：预设方案与端口端点 -->
                    <DockPanel Grid.Row="0" Margin="0,0,0,12">
                        <StackPanel Orientation="Horizontal" VerticalAlignment="Center">
                            <TextBlock Text="预设方案:" Foreground="#A1A1AA" VerticalAlignment="Center" Margin="0,0,8,0" />
                            <ComboBox x:Name="cmbPreset" Width="165" Height="30" Margin="0,0,18,0">
                                <ComboBox.Resources>
                                    <SolidColorBrush x:Key="{x:Static SystemColors.WindowBrushKey}" Color="#27272A" />
                                    <SolidColorBrush x:Key="{x:Static SystemColors.WindowTextBrushKey}" Color="#FFFFFF" />
                                </ComboBox.Resources>
                                <ComboBoxItem Content="Clash Verge (7897)" IsSelected="True" />
                                <ComboBoxItem Content="Clash 原版 (7890)" />
                                <ComboBoxItem Content="v2rayN (10809)" />
                                <ComboBoxItem Content="Sing-box (20808)" />
                                <ComboBoxItem Content="自定义端口" />
                            </ComboBox>

                            <TextBlock Text="HTTP 端点:" Foreground="#A1A1AA" VerticalAlignment="Center" Margin="0,0,6,0" />
                            <TextBox x:Name="txtHttpPort" Text="127.0.0.1:7897" Width="140" Height="30" Margin="0,0,14,0" />

                            <TextBlock Text="SOCKS5 端点:" Foreground="#A1A1AA" VerticalAlignment="Center" Margin="0,0,6,0" />
                            <TextBox x:Name="txtSocksPort" Text="127.0.0.1:7898" Width="140" Height="30" />
                        </StackPanel>
                    </DockPanel>

                    <!-- 第二行：操作按钮组 (靠右完整排开，绝无遮挡) -->
                    <DockPanel Grid.Row="1">
                        <TextBlock Text="💡 修改前程序会自动创建备份快照，支持一键还原" VerticalAlignment="Center" FontSize="11" Foreground="#71717A" />
                        <StackPanel Orientation="Horizontal" HorizontalAlignment="Right">
                            <Button x:Name="btnGlobalEnable" Style="{StaticResource PrimaryButton}" Content="⚡ 一键全开" Margin="0,0,8,0" Padding="14,6" Height="32" ToolTip="一键启用 Windows、环境、Git、npm 代理" />
                            <Button x:Name="btnGlobalDisable" Style="{StaticResource DangerButton}" Content="🛑 一键全关" Margin="0,0,8,0" Padding="14,6" Height="32" ToolTip="一键关闭全部所选代理" />
                            <Button x:Name="btnRefresh" Content="🔄 刷新检测" Margin="0,0,8,0" Padding="12,6" Height="32" />
                            <Button x:Name="btnRestore" Content="⏱️ 还原快照" Margin="0,0,8,0" Padding="12,6" Height="32" />
                            <Button x:Name="btnWinSettings" Content="⚙️ Windows 设置" Padding="12,6" Height="32" />
                        </StackPanel>
                    </DockPanel>
                </Grid>
            </Border>

            <!-- 2. Four Core Cards (2x2 Grid) 充足留白 -->
            <Grid Grid.Row="2" Margin="0,0,0,16">
                <Grid.RowDefinitions>
                    <RowDefinition Height="Auto" />
                    <RowDefinition Height="Auto" />
                </Grid.RowDefinitions>
                <Grid.ColumnDefinitions>
                    <ColumnDefinition Width="*" />
                    <ColumnDefinition Width="*" />
                </Grid.ColumnDefinitions>

                <!-- Card 1: Windows 系统代理 (WinINET) -->
                <Border Grid.Row="0" Grid.Column="0" Background="#18181B" BorderBrush="#27272A" BorderThickness="1" CornerRadius="8" Padding="16" Margin="0,0,8,12">
                    <Grid>
                        <Grid.RowDefinitions>
                            <RowDefinition Height="Auto" />
                            <RowDefinition Height="Auto" />
                            <RowDefinition Height="Auto" />
                        </Grid.RowDefinitions>
                        <DockPanel Grid.Row="0">
                            <TextBlock Text="🖥️ Windows 系统代理 (WinINET)" FontWeight="SemiBold" FontSize="14" Foreground="#FFFFFF" />
                            <Border x:Name="badgeWinInet" HorizontalAlignment="Right" Background="#27272A" CornerRadius="10" Padding="8,2">
                                <TextBlock x:Name="txtWinInetBadge" Text="⚪ 未开启" FontSize="11" Foreground="#71717A" />
                            </Border>
                        </DockPanel>
                        <StackPanel Grid.Row="1" Margin="0,12,0,12">
                            <TextBlock Text="当前配置代理服务器：" FontSize="11" Foreground="#71717A" />
                            <TextBlock x:Name="txtWinInetServer" Text="未配置" FontSize="13" Foreground="#38BDF8" Margin="0,3,0,8" TextTrimming="CharacterEllipsis" />
                            <TextBlock Text="绕过本地地址 (ProxyOverride)：" FontSize="11" Foreground="#71717A" />
                            <TextBlock x:Name="txtWinInetOverride" Text="—" FontSize="12" Foreground="#A1A1AA" TextTrimming="CharacterEllipsis" />
                        </StackPanel>
                        <StackPanel Grid.Row="2" Orientation="Horizontal" HorizontalAlignment="Right">
                            <Button x:Name="btnWinInetOn" Content="启用此项" Margin="0,0,6,0" Width="80" />
                            <Button x:Name="btnWinInetOff" Content="关闭" Width="60" />
                        </StackPanel>
                    </Grid>
                </Border>

                <!-- Card 2: 用户环境变量 -->
                <Border Grid.Row="0" Grid.Column="1" Background="#18181B" BorderBrush="#27272A" BorderThickness="1" CornerRadius="8" Padding="16" Margin="8,0,0,12">
                    <Grid>
                        <Grid.RowDefinitions>
                            <RowDefinition Height="Auto" />
                            <RowDefinition Height="Auto" />
                            <RowDefinition Height="Auto" />
                        </Grid.RowDefinitions>
                        <DockPanel Grid.Row="0">
                            <TextBlock Text="💻 用户环境变量 (Persistent)" FontWeight="SemiBold" FontSize="14" Foreground="#FFFFFF" />
                            <Border x:Name="badgeUserEnv" HorizontalAlignment="Right" Background="#27272A" CornerRadius="10" Padding="8,2">
                                <TextBlock x:Name="txtUserEnvBadge" Text="⚪ 未配置" FontSize="11" Foreground="#71717A" />
                            </Border>
                        </DockPanel>
                        <StackPanel Grid.Row="1" Margin="0,12,0,12">
                            <TextBlock Text="HTTP_PROXY / HTTPS_PROXY：" FontSize="11" Foreground="#71717A" />
                            <TextBlock x:Name="txtEnvHttp" Text="未配置" FontSize="13" Foreground="#38BDF8" Margin="0,3,0,8" TextTrimming="CharacterEllipsis" />
                            <TextBlock Text="ALL_PROXY (SOCKS5)：" FontSize="11" Foreground="#71717A" />
                            <TextBlock x:Name="txtEnvAll" Text="—" FontSize="12" Foreground="#A1A1AA" TextTrimming="CharacterEllipsis" />
                        </StackPanel>
                        <StackPanel Grid.Row="2" Orientation="Horizontal" HorizontalAlignment="Right">
                            <Button x:Name="btnCopyEnvCmd" Content="📋 复制 PowerShell 命令" Margin="0,0,6,0" ToolTip="仅适用于 PowerShell，不适用于 CMD" />
                            <Button x:Name="btnUserEnvOn" Content="写入环境" Margin="0,0,6,0" Width="80" />
                            <Button x:Name="btnUserEnvOff" Content="清除" Width="60" />
                        </StackPanel>
                    </Grid>
                </Border>

                <!-- Card 3: Git 全局代理 -->
                <Border Grid.Row="1" Grid.Column="0" Background="#18181B" BorderBrush="#27272A" BorderThickness="1" CornerRadius="8" Padding="16" Margin="0,0,8,0">
                    <Grid>
                        <Grid.RowDefinitions>
                            <RowDefinition Height="Auto" />
                            <RowDefinition Height="Auto" />
                            <RowDefinition Height="Auto" />
                        </Grid.RowDefinitions>
                        <DockPanel Grid.Row="0">
                            <TextBlock Text="🐙 Git 全局代理 (git config)" FontWeight="SemiBold" FontSize="14" Foreground="#FFFFFF" />
                            <Border x:Name="badgeGit" HorizontalAlignment="Right" Background="#27272A" CornerRadius="10" Padding="8,2">
                                <TextBlock x:Name="txtGitBadge" Text="⚪ 未配置" FontSize="11" Foreground="#71717A" />
                            </Border>
                        </DockPanel>
                        <StackPanel Grid.Row="1" Margin="0,12,0,12">
                            <TextBlock Text="http.proxy 当前值：" FontSize="11" Foreground="#71717A" />
                            <TextBlock x:Name="txtGitHttp" Text="未配置 (直连)" FontSize="13" Foreground="#38BDF8" Margin="0,3,0,8" TextTrimming="CharacterEllipsis" />
                            <TextBlock Text="生效范围：全局 Git 仓库 clone &amp; fetch" FontSize="11" Foreground="#71717A" />
                        </StackPanel>
                        <StackPanel Grid.Row="2" Orientation="Horizontal" HorizontalAlignment="Right">
                            <Button x:Name="btnGitOn" Content="设置 Git 代理" Margin="0,0,6,0" />
                            <Button x:Name="btnGitOff" Content="清除" Width="60" />
                        </StackPanel>
                    </Grid>
                </Border>

                <!-- Card 4: npm 用户代理 -->
                <Border Grid.Row="1" Grid.Column="1" Background="#18181B" BorderBrush="#27272A" BorderThickness="1" CornerRadius="8" Padding="16" Margin="8,0,0,0">
                    <Grid>
                        <Grid.RowDefinitions>
                            <RowDefinition Height="Auto" />
                            <RowDefinition Height="Auto" />
                            <RowDefinition Height="Auto" />
                        </Grid.RowDefinitions>
                        <DockPanel Grid.Row="0">
                            <TextBlock Text="📦 npm 包管理代理 (.npmrc)" FontWeight="SemiBold" FontSize="14" Foreground="#FFFFFF" />
                            <Border x:Name="badgeNpm" HorizontalAlignment="Right" Background="#27272A" CornerRadius="10" Padding="8,2">
                                <TextBlock x:Name="txtNpmBadge" Text="⚪ 未配置" FontSize="11" Foreground="#71717A" />
                            </Border>
                        </DockPanel>
                        <StackPanel Grid.Row="1" Margin="0,12,0,12">
                            <TextBlock Text="npm proxy / https-proxy：" FontSize="11" Foreground="#71717A" />
                            <TextBlock x:Name="txtNpmHttp" Text="未配置 (直连)" FontSize="13" Foreground="#38BDF8" Margin="0,3,0,8" TextTrimming="CharacterEllipsis" />
                            <TextBlock Text="生效范围：用户级 npm install / npx 下载" FontSize="11" Foreground="#71717A" />
                        </StackPanel>
                        <StackPanel Grid.Row="2" Orientation="Horizontal" HorizontalAlignment="Right">
                            <Button x:Name="btnNpmOn" Content="设置 npm 代理" Margin="0,0,6,0" />
                            <Button x:Name="btnNpmOff" Content="清除" Width="60" />
                        </StackPanel>
                    </Grid>
                </Border>
            </Grid>

            <!-- 3. Managed Apps List & Process Tree Center (独立代理应用管理与进程树中心) -->
            <Border Grid.Row="3" Background="#18181B" BorderBrush="#2563EB" BorderThickness="1" CornerRadius="8" Padding="16" Margin="0,0,0,14">
                <Grid>
                    <Grid.RowDefinitions>
                        <RowDefinition Height="Auto" />
                        <RowDefinition Height="Auto" />
                        <RowDefinition Height="Auto" />
                        <RowDefinition Height="Auto" />
                    </Grid.RowDefinitions>

                    <!-- 标题栏与原理解析提示 -->
                    <DockPanel Grid.Row="0" Margin="0,0,0,10">
                        <StackPanel Orientation="Horizontal" VerticalAlignment="Center">
                            <TextBlock Text="🚀 独立代理应用中心与进程树管理" FontWeight="Bold" FontSize="15" Foreground="#60A5FA" />
                            <Border Background="#1E293B" CornerRadius="4" Padding="6,2" Margin="10,0,0,0">
                                <TextBlock Text="环境变量继承，不强制接管网络" FontSize="11" Foreground="#93C5FD" />
                            </Border>
                        </StackPanel>
                        <Button x:Name="btnRefreshAppList" Content="🔄 刷新进程状态" HorizontalAlignment="Right" Padding="8,3" FontSize="11" />
                    </DockPanel>

                    <!-- 原理解读 Tip -->
                    <Border Grid.Row="1" Background="#0F172A" BorderBrush="#1E293B" BorderThickness="1" CornerRadius="6" Padding="10,8" Margin="0,0,0,12">
                        <TextBlock Text="💡 提示：在【环境变量注入模式】下，Windows 会将代理环境自动传递给该软件衍生的所有子进程与孙进程（例如 VSCode 内部运行的终端、git、npm、pip 等会继承变量，但只有支持这些变量的软件才会使用代理）；点击【🛑 结束进程树】可一键终止父进程及其所有派生子进程。" FontSize="11" Foreground="#94A3B8" TextWrapping="Wrap" />
                    </Border>

                    <!-- 动态应用列表容器 (StackPanel 承载卡片) -->
                    <StackPanel Grid.Row="2" x:Name="panelAppItems" Margin="0,0,0,14">
                        <!-- 动态生成的应用卡片会填充在这里 -->
                    </StackPanel>

                    <!-- 添加新自定义应用区域 -->
                    <Border Grid.Row="3" Background="#1E1E24" BorderBrush="#3F3F46" BorderThickness="1" CornerRadius="6" Padding="14">
                        <Grid>
                            <Grid.RowDefinitions>
                                <RowDefinition Height="Auto" />
                                <RowDefinition Height="Auto" />
                            </Grid.RowDefinitions>

                            <TextBlock Grid.Row="0" Text="➕ 添加新应用到独立代理列表" FontWeight="SemiBold" FontSize="13" Foreground="#F4F4F5" Margin="0,0,0,10" />

                            <Grid Grid.Row="1">
                                <Grid.ColumnDefinitions>
                                    <ColumnDefinition Width="Auto" />
                                    <ColumnDefinition Width="140" />
                                    <ColumnDefinition Width="Auto" />
                                    <ColumnDefinition Width="*" />
                                    <ColumnDefinition Width="Auto" />
                                    <ColumnDefinition Width="Auto" />
                                    <ColumnDefinition Width="Auto" />
                                    <ColumnDefinition Width="160" />
                                    <ColumnDefinition Width="Auto" />
                                </Grid.ColumnDefinitions>

                                <TextBlock Grid.Column="0" Text="应用名:" Foreground="#A1A1AA" VerticalAlignment="Center" Margin="0,0,6,0" />
                                <TextBox x:Name="txtNewAppName" Grid.Column="1" Height="32" Margin="0,0,10,0" VerticalContentAlignment="Center" ToolTip="例如：Cursor / 微信 / 游戏" />

                                <TextBlock Grid.Column="2" Text="程序路径:" Foreground="#A1A1AA" VerticalAlignment="Center" Margin="0,0,6,0" />
                                <TextBox x:Name="txtNewAppPath" Grid.Column="3" Height="32" Margin="0,0,6,0" VerticalContentAlignment="Center" ToolTip="可执行文件完整路径 (.exe)" />
                                <Button x:Name="btnBrowseNewApp" Grid.Column="4" Content="📂 浏览..." Height="32" Margin="0,0,6,0" Width="72" />
                                <Button x:Name="btnPickRunningApp" Grid.Column="5" Content="⚡ 运行中选择..." Height="32" Margin="0,0,10,0" Width="108" ToolTip="直接从当前打开的软件/窗口中挑选，免去查找路径！" />

                                <TextBlock Grid.Column="6" Text="模式:" Foreground="#A1A1AA" VerticalAlignment="Center" Margin="0,0,6,0" />
                                <ComboBox x:Name="cmbNewAppMode" Grid.Column="7" Height="32" Width="160" Margin="0,0,10,0">
                                    <ComboBoxItem Content="环境变量 (树级继承)" IsSelected="True" />
                                    <ComboBoxItem Content="Chromium 参数" />
                                </ComboBox>

                                <Button x:Name="btnAddNewApp" Grid.Column="8" Style="{StaticResource PrimaryButton}" Content="➕ 添加到列表" Height="32" Padding="14,4" />
                            </Grid>
                        </Grid>
                    </Border>
                </Grid>
            </Border>

            <!-- 4. Footer Status Bar -->
            <DockPanel Grid.Row="4" Margin="4,0,4,0">
                <TextBlock x:Name="txtFooterLog" Text="就绪" FontSize="11" Foreground="#71717A" />
                <TextBlock x:Name="txtClashInfo" Text="" FontSize="11" Foreground="#A1A1AA" HorizontalAlignment="Right" />
            </DockPanel>
        </Grid>
    </ScrollViewer>
</Window>
'@

    $xamlText = $xaml.OuterXml
    $reader = New-Object System.Xml.XmlNodeReader $xaml
    $window = [Windows.Markup.XamlReader]::Load($reader)

    # 提取所有基础控件
    $controlNames = @(
        'badgePortStatus', 'dotHttpPort', 'txtPortSummary',
        'cmbPreset', 'txtHttpPort', 'txtSocksPort',
        'btnGlobalEnable', 'btnGlobalDisable', 'btnRefresh', 'btnRestore', 'btnWinSettings',
        'badgeWinInet', 'txtWinInetBadge', 'txtWinInetServer', 'txtWinInetOverride', 'btnWinInetOn', 'btnWinInetOff',
        'badgeUserEnv', 'txtUserEnvBadge', 'txtEnvHttp', 'txtEnvAll', 'btnCopyEnvCmd', 'btnUserEnvOn', 'btnUserEnvOff',
        'badgeGit', 'txtGitBadge', 'txtGitHttp', 'btnGitOn', 'btnGitOff',
        'badgeNpm', 'txtNpmBadge', 'txtNpmHttp', 'btnNpmOn', 'btnNpmOff',
        'panelAppItems', 'btnRefreshAppList', 'txtNewAppName', 'txtNewAppPath', 'btnBrowseNewApp', 'btnPickRunningApp', 'cmbNewAppMode', 'btnAddNewApp',
        'txtFooterLog', 'txtClashInfo'
    )
    $controls = @{}
    foreach ($cName in $controlNames) {
        $elem = $window.FindName($cName)
        if ($elem) { $controls[$cName] = $elem }
    }

    # 动态扫描兜底
    $regexMatches = [regex]::Matches($xamlText, '(?i)(?:x:)?Name\s*=\s*"([^"]+)"')
    foreach ($m in $regexMatches) {
        $n = $m.Groups[1].Value
        if (-not $controls.ContainsKey($n)) {
            $elem = $window.FindName($n)
            if ($elem) { $controls[$n] = $elem }
        }
    }

    # 常用画刷常数
    $brushGreenBg = [System.Windows.Media.BrushConverter]::new().ConvertFromString("#064E3B")
    $brushGreenFg = [System.Windows.Media.BrushConverter]::new().ConvertFromString("#34D399")
    $brushGrayBg  = [System.Windows.Media.BrushConverter]::new().ConvertFromString("#27272A")
    $brushGrayFg  = [System.Windows.Media.BrushConverter]::new().ConvertFromString("#71717A")
    $brushDotOn   = [System.Windows.Media.BrushConverter]::new().ConvertFromString("#10B981")
    $brushDotOff  = [System.Windows.Media.BrushConverter]::new().ConvertFromString("#EF4444")
    $brushItemBg  = [System.Windows.Media.BrushConverter]::new().ConvertFromString("#1E1E24")
    $brushBorder  = [System.Windows.Media.BrushConverter]::new().ConvertFromString("#334155")
    $brushTextDim = [System.Windows.Media.BrushConverter]::new().ConvertFromString("#94A3B8")
    $brushWhite   = [System.Windows.Media.BrushConverter]::new().ConvertFromString("#FFFFFF")

    # ----------------- 渲染独立代理应用列表 -----------------
    $renderAppList = {
        $panel = $controls['panelAppItems']
        if ($null -eq $panel) { return }
        $panel.Children.Clear()

        $apps = Load-ManagedApps
        if ($apps.Count -eq 0) {
            $emptyBlock = New-Object System.Windows.Controls.TextBlock
            $emptyBlock.Text = "暂无配置的应用。可在下方添加常用程序（如 VSCode、Chrome、Git 客户端等）。"
            $emptyBlock.Foreground = $brushGrayFg
            $emptyBlock.FontSize = 12
            $emptyBlock.Margin = New-Object System.Windows.Thickness(0, 4, 0, 4)
            [void]$panel.Children.Add($emptyBlock)
            return
        }

        foreach ($app in $apps) {
            $appId = $app.Id
            $status = Get-AppRunningStatus $appId

            # 单行容器 Border
            $itemBorder = New-Object System.Windows.Controls.Border
            $itemBorder.Background = $brushItemBg
            $itemBorder.BorderBrush = $brushBorder
            $itemBorder.BorderThickness = New-Object System.Windows.Thickness(1)
            $itemBorder.CornerRadius = New-Object System.Windows.CornerRadius(6)
            $itemBorder.Padding = New-Object System.Windows.Thickness(12, 10, 12, 10)
            $itemBorder.Margin = New-Object System.Windows.Thickness(0, 0, 0, 8)

            $grid = New-Object System.Windows.Controls.Grid
            $col0 = New-Object System.Windows.Controls.ColumnDefinition; $col0.Width = New-Object System.Windows.GridLength(1, [System.Windows.GridUnitType]::Star)
            $col1 = New-Object System.Windows.Controls.ColumnDefinition; $col1.Width = [System.Windows.GridLength]::Auto
            $col2 = New-Object System.Windows.Controls.ColumnDefinition; $col2.Width = [System.Windows.GridLength]::Auto
            [void]$grid.ColumnDefinitions.Add($col0)
            [void]$grid.ColumnDefinitions.Add($col1)
            [void]$grid.ColumnDefinitions.Add($col2)

            # 左侧：名称与路径
            $spInfo = New-Object System.Windows.Controls.StackPanel
            $spInfo.Orientation = [System.Windows.Controls.Orientation]::Vertical

            $spTitle = New-Object System.Windows.Controls.StackPanel
            $spTitle.Orientation = [System.Windows.Controls.Orientation]::Horizontal

            $tbName = New-Object System.Windows.Controls.TextBlock
            $tbName.Text = $app.Name
            $tbName.FontWeight = [System.Windows.FontWeights]::SemiBold
            $tbName.FontSize = 13
            $tbName.Foreground = $brushWhite
            [void]$spTitle.Children.Add($tbName)

            # 模式 Badge
            $badgeMode = New-Object System.Windows.Controls.Border
            $badgeMode.Background = [System.Windows.Media.BrushConverter]::new().ConvertFromString("#1E293B")
            $badgeMode.CornerRadius = New-Object System.Windows.CornerRadius(4)
            $badgeMode.Padding = New-Object System.Windows.Thickness(6, 1, 6, 1)
            $badgeMode.Margin = New-Object System.Windows.Thickness(8, 0, 0, 0)
            $txtMode = New-Object System.Windows.Controls.TextBlock
            $txtMode.Text = if ($app.Mode -eq 'Chromium') { "Chromium 参数" } else { "环境变量 (树级继承)" }
            $txtMode.FontSize = 10
            $txtMode.Foreground = [System.Windows.Media.BrushConverter]::new().ConvertFromString("#38BDF8")
            $badgeMode.Child = $txtMode
            [void]$spTitle.Children.Add($badgeMode)

            [void]$spInfo.Children.Add($spTitle)

            $tbPath = New-Object System.Windows.Controls.TextBlock
            $tbPath.Text = $app.Path
            $tbPath.FontSize = 11
            $tbPath.Foreground = $brushTextDim
            $tbPath.Margin = New-Object System.Windows.Thickness(0, 3, 0, 0)
            $tbPath.TextTrimming = [System.Windows.TextTrimming]::CharacterEllipsis
            [void]$spInfo.Children.Add($tbPath)

            [System.Windows.Controls.Grid]::SetColumn($spInfo, 0)
            [void]$grid.Children.Add($spInfo)

            # 中间：运行状态徽章
            $borderStatus = New-Object System.Windows.Controls.Border
            $borderStatus.CornerRadius = New-Object System.Windows.CornerRadius(10)
            $borderStatus.Padding = New-Object System.Windows.Thickness(10, 3, 10, 3)
            $borderStatus.VerticalAlignment = [System.Windows.VerticalAlignment]::Center
            $borderStatus.Margin = New-Object System.Windows.Thickness(12, 0, 16, 0)

            $txtStatus = New-Object System.Windows.Controls.TextBlock
            $txtStatus.FontSize = 11

            if ($status.Running) {
                $borderStatus.Background = $brushGreenBg
                $txtStatus.Text = "🟢 运行中 (PID: $($status.Pid))"
                $txtStatus.Foreground = $brushGreenFg
            } else {
                $borderStatus.Background = $brushGrayBg
                $txtStatus.Text = "⚪ 未运行"
                $txtStatus.Foreground = $brushGrayFg
            }
            $borderStatus.Child = $txtStatus
            [System.Windows.Controls.Grid]::SetColumn($borderStatus, 1)
            [void]$grid.Children.Add($borderStatus)

            # 右侧：操作按钮组
            $spOps = New-Object System.Windows.Controls.StackPanel
            $spOps.Orientation = [System.Windows.Controls.Orientation]::Horizontal
            $spOps.VerticalAlignment = [System.Windows.VerticalAlignment]::Center

            # 启动按钮
            $btnStart = New-Object System.Windows.Controls.Button
            $btnStart.Content = "🚀 启动代理"
            $btnStart.Height = 28
            $btnStart.Padding = New-Object System.Windows.Thickness(10, 3, 10, 3)
            $btnStart.Margin = New-Object System.Windows.Thickness(0, 0, 6, 0)
            $btnStart.Tag = $app.Id
            $btnStart.Add_Click({
                param($s, $e)
                $http = $controls['txtHttpPort'].Text.Trim()
                $socks = $controls['txtSocksPort'].Text.Trim()
                try {
                    $startedProcessId = Start-ManagedApp ([string]$s.Tag) $http $socks
                    $controls['txtFooterLog'].Text = "已携带代理配置启动。PID: $startedProcessId（实际效果取决于应用支持）"
                    & $renderAppList
                } catch {
                    [System.Windows.MessageBox]::Show("启动失败：$($_.Exception.Message)", "启动错误", "OK", "Error") | Out-Null
                }
            })
            [void]$spOps.Children.Add($btnStart)

            # 结束树级进程按钮
            if ($status.Running) {
                $btnKill = New-Object System.Windows.Controls.Button
                $btnKill.Content = "🛑 结束进程树"
                $btnKill.Height = 28
                $btnKill.Padding = New-Object System.Windows.Thickness(10, 3, 10, 3)
                $btnKill.Margin = New-Object System.Windows.Thickness(0, 0, 6, 0)
                $btnKill.Foreground = [System.Windows.Media.BrushConverter]::new().ConvertFromString("#EF4444")
                $btnKill.Tag = $app.Id
                $btnKill.Add_Click({
                    param($s, $e)
                    if ([System.Windows.MessageBox]::Show('将强制结束应用及其子进程，请先保存数据。是否继续？', '确认结束', 'YesNo', 'Warning') -ne 'Yes') { return }
                    try {
                        $stopped = Stop-ManagedAppTree ([string]$s.Tag)
                        $controls['txtFooterLog'].Text = if ($stopped) { '结束进程操作完成。' } else { '没有可结束的受管进程。' }
                        & $renderAppList
                    } catch { [System.Windows.MessageBox]::Show($_.Exception.Message, '结束失败', 'OK', 'Error') | Out-Null }
                })
                [void]$spOps.Children.Add($btnKill)
            }

            # 移除按钮
            $btnDel = New-Object System.Windows.Controls.Button
            $btnDel.Content = "🗑️"
            $btnDel.Height = 28
            $btnDel.Width = 32
            $btnDel.Padding = New-Object System.Windows.Thickness(4, 2, 4, 2)
            $btnDel.ToolTip = "从列表中移除此应用配置"
            $btnDel.Tag = $app.Id
            $btnDel.Add_Click({
                param($s, $e)
                try {
                    $remain = (Load-ManagedApps) | Where-Object { $_.Id -ne [string]$s.Tag }
                    Save-ManagedApps $remain
                    & $renderAppList
                } catch { [System.Windows.MessageBox]::Show($_.Exception.Message, '删除失败', 'OK', 'Error') | Out-Null }
            })
            [void]$spOps.Children.Add($btnDel)

            [System.Windows.Controls.Grid]::SetColumn($spOps, 2)
            [void]$grid.Children.Add($spOps)

            $itemBorder.Child = $grid
            [void]$panel.Children.Add($itemBorder)
        }
    }

    # 核心刷新逻辑
    $doRefresh = {
        try {
            $controls['txtFooterLog'].Text = "正在检测系统网络与代理配置..."
            $state = Get-ProxyState

            # 1. 端口存活状态
            $httpUp = Test-PortQuick $controls['txtHttpPort'].Text
            $socksUp = Test-PortQuick $controls['txtSocksPort'].Text
            if ($httpUp) {
                $controls['dotHttpPort'].Fill = $brushDotOn
                $controls['txtPortSummary'].Text = "代理端口在线 (HTTP 🟢 / SOCKS $(if($socksUp){'🟢'}else{'⚪'}))"
                $controls['txtPortSummary'].Foreground = $brushGreenFg
            } else {
                $controls['dotHttpPort'].Fill = $brushDotOff
                $controls['txtPortSummary'].Text = "代理端口未监听 (请确保客户端已运行)"
                $controls['txtPortSummary'].Foreground = $brushGrayFg
            }

            # 2. Windows 系统代理 (WinINET)
            $winOn = ($state.WinInet.ProxyEnable -eq 1)
            if ($winOn) {
                $controls['badgeWinInet'].Background = $brushGreenBg
                $controls['txtWinInetBadge'].Text = "🟢 已启用"
                $controls['txtWinInetBadge'].Foreground = $brushGreenFg
            } else {
                $controls['badgeWinInet'].Background = $brushGrayBg
                $controls['txtWinInetBadge'].Text = "⚪ 未开启"
                $controls['txtWinInetBadge'].Foreground = $brushGrayFg
            }
            $controls['txtWinInetServer'].Text = if ($state.WinInet.ProxyServer) { $state.WinInet.ProxyServer } else { "未配置" }
            $controls['txtWinInetOverride'].Text = if ($state.WinInet.ProxyOverride) { $state.WinInet.ProxyOverride } else { "—" }

            # 3. 用户环境变量
            $hasEnvHttp = -not [string]::IsNullOrWhiteSpace($state.UserEnvironment['HTTP_PROXY'])
            if ($hasEnvHttp) {
                $controls['badgeUserEnv'].Background = $brushGreenBg
                $controls['txtUserEnvBadge'].Text = "🟢 已配置"
                $controls['txtUserEnvBadge'].Foreground = $brushGreenFg
            } else {
                $controls['badgeUserEnv'].Background = $brushGrayBg
                $controls['txtUserEnvBadge'].Text = "⚪ 未配置"
                $controls['txtUserEnvBadge'].Foreground = $brushGrayFg
            }
            $controls['txtEnvHttp'].Text = if ($hasEnvHttp) { $state.UserEnvironment['HTTP_PROXY'] } else { "未配置" }
            $controls['txtEnvAll'].Text = if ($state.UserEnvironment['ALL_PROXY']) { $state.UserEnvironment['ALL_PROXY'] } else { "—" }

            # 4. Git 代理
            $hasGit = -not [string]::IsNullOrWhiteSpace($state.Git.HttpProxy)
            if ($hasGit) {
                $controls['badgeGit'].Background = $brushGreenBg
                $controls['txtGitBadge'].Text = "🟢 已启用"
                $controls['txtGitBadge'].Foreground = $brushGreenFg
            } else {
                $controls['badgeGit'].Background = $brushGrayBg
                $controls['txtGitBadge'].Text = "⚪ 未配置"
                $controls['txtGitBadge'].Foreground = $brushGrayFg
            }
            $controls['txtGitHttp'].Text = if ($hasGit) { $state.Git.HttpProxy } else { "未配置 (直连)" }

            # 5. npm 代理
            $hasNpm = -not [string]::IsNullOrWhiteSpace($state.Npm.Proxy)
            if ($hasNpm) {
                $controls['badgeNpm'].Background = $brushGreenBg
                $controls['txtNpmBadge'].Text = "🟢 已启用"
                $controls['txtNpmBadge'].Foreground = $brushGreenFg
            } else {
                $controls['badgeNpm'].Background = $brushGrayBg
                $controls['txtNpmBadge'].Text = "⚪ 未配置"
                $controls['txtNpmBadge'].Foreground = $brushGrayFg
            }
            $controls['txtNpmHttp'].Text = if ($hasNpm) { $state.Npm.Proxy } else { "未配置 (直连)" }

            foreach ($entry in @(@('WinInet', 'txtWinInetBadge', 'txtWinInetServer'), @('UserEnvironment', 'txtUserEnvBadge', 'txtEnvHttp'), @('Git', 'txtGitBadge', 'txtGitHttp'), @('Npm', 'txtNpmBadge', 'txtNpmHttp'))) {
                if (-not $state.ReadStatus.($entry[0]).Success) {
                    $controls[$entry[1]].Text = '读取失败 / 不可用'
                    $controls[$entry[2]].Text = $state.ReadStatus.($entry[0]).Error
                }
            }

            # Clash Verge 状态
            if ($state.ClashVerge.Installed) {
                $mode = if ($state.ClashVerge.Mode) { $state.ClashVerge.Mode } else { "未知" }
                $tun = if ($state.ClashVerge.TunEnabled -eq 'true') { 'TUN 开启' } else { 'TUN 关闭' }
                $controls['txtClashInfo'].Text = "Clash Verge: 核心 $mode | $tun"
            } else {
                $controls['txtClashInfo'].Text = ""
            }

            # 刷新独立应用列表
            & $renderAppList

            $controls['txtFooterLog'].Text = "状态已于 $($state.CapturedAt) 刷新完成"
        } catch {
            $controls['txtFooterLog'].Text = "检测提示: $($_.Exception.Message)"
        }
    }

    # 预设方案下拉切换
    $controls['cmbPreset'].Add_SelectionChanged({
        $item = $controls['cmbPreset'].SelectedItem
        if ($null -eq $item) { return }
        switch -Regex ($item.Content) {
            'Clash Verge' {
                $controls['txtHttpPort'].Text = '127.0.0.1:7897'
                $controls['txtSocksPort'].Text = '127.0.0.1:7898'
            }
            'Clash 原版' {
                $controls['txtHttpPort'].Text = '127.0.0.1:7890'
                $controls['txtSocksPort'].Text = '127.0.0.1:7890'
            }
            'v2rayN' {
                $controls['txtHttpPort'].Text = '127.0.0.1:10809'
                $controls['txtSocksPort'].Text = '127.0.0.1:10808'
            }
            'Sing-box' {
                $controls['txtHttpPort'].Text = '127.0.0.1:20808'
                $controls['txtSocksPort'].Text = '127.0.0.1:20808'
            }
        }
        & $doRefresh
    })

    $showChangeResults = {
        param($results)
        $lines = @($results | ForEach-Object {
            if ($_.Success) { "$($_.Scope): 成功" } else { "$($_.Scope): 失败 - $($_.Error)" }
        })
        $failed = @($results | Where-Object { -not $_.Success }).Count -gt 0
        $text = ($lines -join "`n") + "`n`n修改前快照：" + ($results | Select-Object -First 1).Backup
        [System.Windows.MessageBox]::Show($text, "操作结果", "OK", $(if ($failed) { 'Warning' } else { 'Information' })) | Out-Null
    }
    $applyProxy = {
        param([string[]]$scopes, [bool]$enabled)
        try {
            $changes = New-ProxyChanges $scopes $enabled $controls['txtHttpPort'].Text.Trim() $controls['txtSocksPort'].Text.Trim()
            $results = @(Invoke-ProxyChange $changes)
            & $doRefresh
            & $showChangeResults $results
        } catch {
            [System.Windows.MessageBox]::Show("操作失败：$($_.Exception.Message)", "错误", "OK", "Error") | Out-Null
        }
    }
    $controls['btnGlobalEnable'].Add_Click({ & $applyProxy @('WinInet', 'UserEnvironment', 'Git', 'Npm') $true })
    $controls['btnGlobalDisable'].Add_Click({ & $applyProxy @('WinInet', 'UserEnvironment', 'Git', 'Npm') $false })
    $controls['btnWinInetOn'].Add_Click({ & $applyProxy @('WinInet') $true })
    $controls['btnWinInetOff'].Add_Click({ & $applyProxy @('WinInet') $false })
    $controls['btnUserEnvOn'].Add_Click({ & $applyProxy @('UserEnvironment') $true })
    $controls['btnUserEnvOff'].Add_Click({ & $applyProxy @('UserEnvironment') $false })
    $controls['btnGitOn'].Add_Click({ & $applyProxy @('Git') $true })
    $controls['btnGitOff'].Add_Click({ & $applyProxy @('Git') $false })
    $controls['btnNpmOn'].Add_Click({ & $applyProxy @('Npm') $true })
    $controls['btnNpmOff'].Add_Click({ & $applyProxy @('Npm') $false })

    # 复制临时终端命令
    $controls['btnCopyEnvCmd'].Add_Click({
        $http = $controls['txtHttpPort'].Text.Trim()
        try { Assert-ProxyEndpoints $http '' }
        catch { [System.Windows.MessageBox]::Show($_.Exception.Message, '地址无效', 'OK', 'Error') | Out-Null; return }
        $cmd = "`$env:HTTP_PROXY=`"http://$http`"; `$env:HTTPS_PROXY=`"http://$http`"; `$env:ALL_PROXY=`"http://$http`""
        [System.Windows.Clipboard]::SetText($cmd)
        [System.Windows.MessageBox]::Show("已复制 PowerShell 代理环境变量命令到剪贴板：`n`n$cmd`n`n直接在终端粘贴回车即可临时启用！", "复制成功", "OK", "Information") | Out-Null
    })

    # 刷新按钮
    $controls['btnRefresh'].Add_Click({ & $doRefresh })
    $controls['btnRefreshAppList'].Add_Click({ & $renderAppList })

    # 还原快照
    $controls['btnRestore'].Add_Click({
        $latest = Get-ChildItem -LiteralPath $script:BackupRoot -Filter '*.json' -ErrorAction SilentlyContinue |
            Sort-Object LastWriteTime -Descending | Select-Object -First 1
        if ($null -eq $latest) {
            [System.Windows.MessageBox]::Show("没有找到可恢复的备份快照。", "提示", "OK", "Warning") | Out-Null
            return
        }
        $res = [System.Windows.MessageBox]::Show("将恢复快照：$($latest.Name)`n这会还原 Windows、环境、npm 和 Git 的配置，是否继续？", "确认恢复", "YesNo", "Question")
        if ($res -eq 'Yes') {
            try {
                $results = @(Restore-ProxyBackup $latest.FullName)
                & $doRefresh
                & $showChangeResults $results
            } catch {
                [System.Windows.MessageBox]::Show("恢复失败：$($_.Exception.Message)", "错误", "OK", "Error") | Out-Null
            }
        }
    })

    # 打开系统代理设置
    $controls['btnWinSettings'].Add_Click({
        Start-Process 'ms-settings:network-proxy'
    })

    # 浏览新应用
    $controls['btnBrowseNewApp'].Add_Click({
        $dialog = New-Object System.Windows.Forms.OpenFileDialog
        $dialog.Filter = "可执行文件 (*.exe)|*.exe|所有文件 (*.*)|*.*"
        $dialog.Title = "选择要配置代理的可执行程序"
        if ($dialog.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK) {
            $controls['txtNewAppPath'].Text = $dialog.FileName
            if ([string]::IsNullOrWhiteSpace($controls['txtNewAppName'].Text)) {
                $controls['txtNewAppName'].Text = [System.IO.Path]::GetFileNameWithoutExtension($dialog.FileName)
            }
        }
    })

    # 从正在运行的软件中选择
    $controls['btnPickRunningApp'].Add_Click({
        $result = Show-RunningAppPicker $window
        if ($result.Action -in @('Apply', 'RestartWithProxy') -and $result.Selected) {
            $sel = $result.Selected
            $controls['txtNewAppName'].Text = $sel.Name
            $controls['txtNewAppPath'].Text = $sel.Path
            
            # 智能判断默认模式
            if ($sel.Path -match '(?i)(chrome|msedge|brave)\.exe') {
                $controls['cmbNewAppMode'].SelectedIndex = 1
            } else {
                $controls['cmbNewAppMode'].SelectedIndex = 0
            }

            # 添加到持久化列表
            $mode = if ($controls['cmbNewAppMode'].SelectedIndex -eq 1) { 'Chromium' } else { 'Env' }
            try { $newId = Import-ManagedApp $sel $mode }
            catch {
                [System.Windows.MessageBox]::Show($_.Exception.Message, "导入失败", "OK", "Error") | Out-Null
                return
            }

            if ($result.Action -eq 'RestartWithProxy') {
                $http = $controls['txtHttpPort'].Text.Trim()
                $socks = $controls['txtSocksPort'].Text.Trim()
                try {
                    $null = Assert-ManagedAppReady $newId $http $socks
                    # Reject stale process selections before terminating any process.
                    $targets = @($sel.AllPids | Where-Object { $null -ne $_ })
                    if (-not $targets.Count) { $targets = @($sel.MainPid) }
                    $identities = @{}
                    foreach ($targetId in $targets) {
                        $target = Get-Process -Id $targetId -ErrorAction Stop
                        if ($target.Path -ine $sel.Path) { throw "进程已变化，请重新选择：$targetId" }
                        $identities[$targetId] = $target.StartTime
                    }
                    foreach ($targetId in $targets) {
                        $target = Get-Process -Id $targetId -ErrorAction SilentlyContinue
                        if (-not $target) { continue } # An earlier /T may have already stopped this child.
                        if ($target.Path -ine $sel.Path -or $target.StartTime -ne $identities[$targetId]) { throw "进程已变化，请重新选择：$targetId" }
                        $stopResult = Invoke-SafeCommand 'taskkill.exe' @('/F', '/T', '/PID', [string]$targetId)
                        if (-not $stopResult.Success) { throw "结束进程失败：$($stopResult.Error)" }
                    }
                    $startedProcessId = Start-ManagedApp $newId $http $socks
                    $controls['txtFooterLog'].Text = "已结束选中的应用进程组（共 $($sel.Count) 个实例），并携带代理配置启动应用！主 PID: $startedProcessId"
                } catch {
                    [System.Windows.MessageBox]::Show("重启失败：$($_.Exception.Message)", "启动错误", "OK", "Error") | Out-Null
                }
            } else {
                $controls['txtFooterLog'].Text = "已从运行列表中成功导入应用树 [$($sel.Name)]！"
            }
            & $renderAppList
        }
    })

    # 添加新应用
    $controls['btnAddNewApp'].Add_Click({
        $name = $controls['txtNewAppName'].Text.Trim()
        $path = $controls['txtNewAppPath'].Text.Trim()
        if ([string]::IsNullOrWhiteSpace($name) -or [string]::IsNullOrWhiteSpace($path)) {
            [System.Windows.MessageBox]::Show("请输入应用名称与程序路径！", "提示", "OK", "Warning") | Out-Null
            return
        }
        $mode = if ($controls['cmbNewAppMode'].SelectedIndex -eq 1) { 'Chromium' } else { 'Env' }
        try {
            $null = Import-ManagedApp @{ Name = $name; Path = $path } $mode
            $controls['txtNewAppName'].Text = ""
            $controls['txtNewAppPath'].Text = ""
            & $renderAppList
            $controls['txtFooterLog'].Text = "已将 [$name] 加入列表（相同路径复用已有配置）。"
        } catch { [System.Windows.MessageBox]::Show($_.Exception.Message, '添加失败', 'OK', 'Error') | Out-Null }
    })

    # 窗体渲染完成后立即执行一次全面检测
    $window.Add_ContentRendered({
        & $doRefresh
    })

    [void]$window.ShowDialog()
}

# ----------------- 入口分流 -----------------
if ($Action -eq 'Status') {
    Format-ProxyStateText (Get-ProxyState)
} else {
    Show-ModernWpfManager
}
