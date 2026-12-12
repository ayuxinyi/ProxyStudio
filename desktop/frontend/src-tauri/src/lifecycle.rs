//! macOS window lifecycle. Tray mode is an explicit, session-only pilot;
//! closing the default application still exits. No proxy/configuration writes.

use serde::{Deserialize, Serialize};
use std::sync::{Arc, Mutex, MutexGuard};
use tauri::{
    Manager, Runtime,
    menu::{Menu, MenuItem, MenuItemKind},
    tray::TrayIconBuilder,
};

const TRAY_ID: &str = "proxystudio-session";
const SHOW: &str = "lifecycle-show";
const QUIT: &str = "lifecycle-quit";

#[derive(Default)]
struct Policy {
    tray_ready: bool,
    close_to_tray: bool,
    active: usize,
    quitting: bool,
}

pub struct Session {
    requested: bool,
    policy: Mutex<Policy>,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
enum CloseAction {
    Exit,
    Hide,
    Block,
}

#[derive(Debug, Deserialize, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Preferences {
    close_to_tray: bool,
    auto_update: bool,
}

impl Session {
    pub fn new(requested: bool) -> Self {
        Self {
            requested,
            policy: Mutex::new(Policy {
                close_to_tray: requested,
                ..Policy::default()
            }),
        }
    }
    fn policy(&self) -> MutexGuard<'_, Policy> {
        self.policy
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner)
    }
    pub fn tray_ready(&self) -> bool {
        self.policy().tray_ready
    }
    pub fn preferences(&self) -> Result<Preferences, String> {
        let policy = self.policy();
        if !policy.tray_ready {
            return Err("本次运行未启用菜单栏试用".into());
        }
        Ok(Preferences {
            close_to_tray: policy.close_to_tray,
            auto_update: false,
        })
    }
    pub fn set_preferences(&self, prefs: Preferences) -> Result<(), String> {
        let mut policy = self.policy();
        if !policy.tray_ready {
            return Err("本次运行未启用菜单栏试用".into());
        }
        if prefs.auto_update {
            return Err("Rust 入口尚未支持自动更新".into());
        }
        policy.close_to_tray = prefs.close_to_tray;
        Ok(())
    }
    fn close_action(&self) -> CloseAction {
        let mut policy = self.policy();
        if policy.active > 0 {
            return CloseAction::Block;
        }
        if policy.tray_ready && policy.close_to_tray && !policy.quitting {
            return CloseAction::Hide;
        }
        policy.quitting = true;
        CloseAction::Exit
    }
    fn allow_exit(&self) -> bool {
        let mut policy = self.policy();
        if policy.active > 0 {
            return false;
        }
        policy.quitting = true;
        true
    }
    fn begin(self: &Arc<Self>) -> Result<Operation, String> {
        let mut policy = self.policy();
        if policy.quitting {
            return Err("应用正在退出，未开始修改".into());
        }
        policy.active += 1;
        Ok(Operation(self.clone()))
    }
}

struct Operation(Arc<Session>);
impl Drop for Operation {
    fn drop(&mut self) {
        self.0.policy().active -= 1;
    }
}

// The guard moves into the detached mutation task, so cancellation of the IPC
// waiter cannot allow the app to exit while the transaction still runs.
pub struct MutationGuard<R: Runtime> {
    operation: Option<Operation>,
    app: tauri::AppHandle<R>,
}
pub fn begin_mutation<R: Runtime>(app: &tauri::AppHandle<R>) -> Result<MutationGuard<R>, String> {
    let session = app.state::<Arc<Session>>();
    Ok(MutationGuard {
        operation: Some(session.begin()?),
        app: app.clone(),
    })
}
impl<R: Runtime> Drop for MutationGuard<R> {
    fn drop(&mut self) {
        drop(self.operation.take());
        if self.app.state::<Arc<Session>>().policy().active == 0
            && let Some(window) = self.app.get_webview_window("main")
        {
            let _ = window.set_title(title(&self.app));
        }
    }
}

fn title<R: Runtime>(app: &tauri::AppHandle<R>) -> &'static str {
    if app.state::<crate::ReadState>().is_writable() {
        "ProxyStudio · Rust 写入试用"
    } else {
        "ProxyStudio · Rust 只读"
    }
}

pub fn show_main<R: Runtime>(app: &tauri::AppHandle<R>) {
    let Some(window) = app.get_webview_window("main") else {
        return;
    };
    if let Err(error) = window
        .show()
        .and_then(|_| window.unminimize())
        .and_then(|_| window.set_focus())
    {
        eprintln!("lifecycle: restore window failed: {error}");
    }
}

fn blocked<R: Runtime>(app: &tauri::AppHandle<R>) {
    show_main(app);
    if let Some(window) = app.get_webview_window("main") {
        let _ = window.set_title("ProxyStudio · 正在保存或恢复，请稍后退出");
    }
    eprintln!("lifecycle: exit blocked by active mutation");
}

struct TrayStatus<R: Runtime>(MenuItem<R>);

// AppKit's predefined Quit invokes terminate: directly, bypassing Tauri's
// ExitRequested veto. Keep the default menu, replacing only its final Quit
// item with an action routed through app.exit() and the operation guard.
pub fn desktop_menu<R: Runtime>(app: &tauri::AppHandle<R>) -> tauri::Result<Menu<R>> {
    let menu = Menu::default(app)?;
    let application = menu
        .items()?
        .into_iter()
        .next()
        .and_then(|item| match item {
            MenuItemKind::Submenu(menu) => Some(menu),
            _ => None,
        })
        .ok_or_else(|| std::io::Error::other("missing default macOS application menu"))?;
    let items = application.items()?;
    let Some(MenuItemKind::Predefined(quit)) = items.last() else {
        return Err(std::io::Error::other("missing default macOS Quit item").into());
    };
    let guarded = MenuItem::with_id(app, QUIT, quit.text()?, true, Some("CmdOrCtrl+Q"))?;
    application.remove(quit)?;
    application.insert(&guarded, items.len() - 1)?;
    Ok(menu)
}

pub fn on_menu_event<R: Runtime>(app: &tauri::AppHandle<R>, event: tauri::menu::MenuEvent) {
    match event.id().as_ref() {
        SHOW => show_main(app),
        QUIT => app.exit(0),
        _ => {}
    }
}

pub fn setup<R: Runtime>(app: &mut tauri::App<R>) -> tauri::Result<()> {
    if app.try_state::<Arc<Session>>().is_none() {
        app.manage(Arc::new(Session::new(false)));
    }
    let session = app.state::<Arc<Session>>();
    if session.requested {
        let status = MenuItem::with_id(
            app,
            "lifecycle-status",
            "等待配置状态刷新",
            false,
            None::<&str>,
        )?;
        let show = MenuItem::with_id(app, SHOW, "显示 ProxyStudio", true, None::<&str>)?;
        let quit = MenuItem::with_id(app, QUIT, "退出 ProxyStudio", true, None::<&str>)?;
        let menu = Menu::with_items(app, &[&status, &show, &quit])?;
        // A short native title remains legible in light/dark menu bars and
        // avoids treating the application's multicolor icon as a template.
        TrayIconBuilder::with_id(TRAY_ID)
            .title("PS")
            .tooltip("ProxyStudio · 菜单栏试用")
            .menu(&menu)
            .build(app)?;
        app.manage(TrayStatus(status));
        session.policy().tray_ready = true;
    }
    if session.tray_ready() {
        app.add_capability(include_str!("../runtime-capabilities/tray-pilot.json"))?;
    }
    Ok(())
}

pub fn set_tray_state<R: Runtime>(app: &tauri::AppHandle<R>, on: bool) -> Result<(), String> {
    app.state::<Arc<Session>>().preferences()?;
    let label = if on {
        "界面配置状态：已开启"
    } else {
        "界面配置状态：未开启"
    };
    app.try_state::<TrayStatus<R>>()
        .ok_or("菜单栏尚未就绪")?
        .0
        .set_text(label)
        .map_err(|error| error.to_string())?;
    app.tray_by_id(TRAY_ID)
        .ok_or("菜单栏尚未就绪")?
        .set_tooltip(Some(format!("ProxyStudio · {label}")))
        .map_err(|error| error.to_string())
}

pub fn on_window_event<R: Runtime>(window: &tauri::Window<R>, event: &tauri::WindowEvent) {
    if window.label() != "main" {
        return;
    }
    if let tauri::WindowEvent::CloseRequested { api, .. } = event {
        match window.state::<Arc<Session>>().close_action() {
            CloseAction::Exit => {}
            CloseAction::Block => {
                api.prevent_close();
                blocked(window.app_handle());
            }
            CloseAction::Hide => {
                api.prevent_close();
                if let Err(error) = window.hide() {
                    eprintln!("lifecycle: hide failed: {error}");
                } else {
                    eprintln!("lifecycle: main window hidden");
                }
            }
        }
    }
}

pub fn on_run_event<R: Runtime>(app: &tauri::AppHandle<R>, event: &tauri::RunEvent) {
    match event {
        tauri::RunEvent::ExitRequested { api, .. } => {
            if !app.state::<Arc<Session>>().allow_exit() {
                api.prevent_exit();
                blocked(app);
            }
        }
        #[cfg(target_os = "macos")]
        tauri::RunEvent::Reopen { .. } => show_main(app),
        tauri::RunEvent::Exit => {
            #[cfg(target_os = "macos")]
            proxy_lifecycle::clear();
            let _ = app.remove_tray_by_id(TRAY_ID);
        }
        _ => {}
    }
}

#[cfg(test)]
mod tests;
