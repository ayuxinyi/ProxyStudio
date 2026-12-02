@echo off
cd /d "%~dp0"
for /f "delims=" %%f in ('dir /b /o-d "ProxyStudio*.exe" 2^>nul') do (start "" "%~dp0%%f" & exit /b)
echo 没有找到 ProxyStudio*.exe，请从 Releases 下载后放到本目录。
pause
