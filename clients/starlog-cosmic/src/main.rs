use iced::widget::{column, text};
use iced::{Element, Sandbox, Settings};

struct Starlog;

#[derive(Debug, Clone)]
enum Message {}

impl Sandbox for Starlog {
    type Message = Message;

    fn new() -> Self {
        Self
    }

    fn title(&self) -> String {
        String::from("Starlog")
    }

    fn update(&mut self, _message: Message) {}

    fn view(&self) -> Element<'_, Message> {
        column![text("Starlog").size(32), text("Cosmic Rust client")]
            .padding(24)
            .into()
    }
}

fn main() -> iced::Result {
    Starlog::run(Settings::default())
}
