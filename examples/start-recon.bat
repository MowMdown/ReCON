@echo off
rem ============================================================
rem  ReCON for Windows: put this file next to recon.exe and
rem  double-click it. Close this window to stop ReCON.
rem
rem  Fill in what you need. Anything left blank (nothing after
rem  the =) uses ReCON's default, shown in [brackets].
rem  Keep the quotes:  set "NAME=value"
rem  A % in a value must be written twice: %%
rem ============================================================

rem ---- Game server RCON (needed for almost everything) --------
rem  IP or host name of the DayZ server  [127.0.0.1: this PC]
set "RCON_HOST=127.0.0.1"
rem  BattlEye RCON port: RConPort in BEServer_x64.cfg  [2306]
rem  (not the game port, which is usually 2302)
set "RCON_PORT=2306"
rem  BattlEye RCON password. Also the password recon-mod uses.
rem  [none: the pages open, but RCON and the mod don't work until
rem  one is entered in Settings on the Players page, and that is
rem  forgotten when ReCON restarts]
set "RCON_PASSWORD="

rem ---- Web page -----------------------------------------------
rem  Address:port the pages are served on  [:8080]
rem  127.0.0.1:8080 = only this PC. :8080 = other PCs too.
rem  Then open http://localhost:8080 in a browser.
set "LISTEN_ADDR=127.0.0.1:8080"

rem ---- Where ReCON keeps its data -----------------------------
rem  The database; its folder also gets @ReCON, map pictures and
rem  the GeoIP database  [data\players.db next to recon.exe]
set "DB_PATH=%LOCALAPPDATA%\ReCON\data\players.db"
if not exist "%LOCALAPPDATA%\ReCON\data" mkdir "%LOCALAPPDATA%\ReCON\data"

rem ---- Server Info page ---------------------------------------
rem  Steam query port: steamQueryPort in serverDZ.cfg  [27016]
set "QUERY_PORT=27016"
rem  serverTime from serverDZ.cfg: SystemTime or 2000/8/31/06/00
rem  (for sunrise and sunset)  [SystemTime]
set "SERVER_TIME=SystemTime"
rem  Map latitude in degrees north, for a map ReCON doesn't know
rem  [the map's own; 45 when unknown]
set "SERVER_LATITUDE="

rem ---- Steam --------------------------------------------------
rem  Turns on the full Steam Profile tab. Free key:
rem  https://steamcommunity.com/dev/apikey  [none]
set "STEAM_API_KEY="
rem  Finding SteamIDs: manual (Search Steam ID button) or auto  [manual]
set "STEAM_SEARCH_MODE="
rem  CPU cores a SteamID search may use  [1]
set "STEAM_SEARCH_CORES="
rem  How hard it works each core: low, medium or high  [medium]
set "STEAM_SEARCH_PRIORITY="
rem  Folder with a steam2guid table  [the data folder]
set "STEAM_TABLE_DIR=%LOCALAPPDATA%\ReCON\data"

rem ---- Country flags next to IPs (MaxMind GeoLite2) -----------
rem  Both from your free MaxMind account's Manage License Keys page
rem  https://www.maxmind.com/en/geolite2/signup  [none: no flags]
set "MAXMIND_ACCOUNT_ID="
set "MAXMIND_LICENSE_KEY="
rem  Where GeoLite2-City.mmdb is kept  [the data folder]
set "GEOIP_DIR=%LOCALAPPDATA%\ReCON\data"

rem  Time zone: ReCON on Windows uses this PC's own time zone
rem  (Windows Settings > Time & language).

rem ============================================================
cd /d "%~dp0"
recon.exe
echo.
echo ReCON stopped. Press any key to close this window.
pause >nul
