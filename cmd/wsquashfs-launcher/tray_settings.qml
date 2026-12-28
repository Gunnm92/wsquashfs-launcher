// Fenêtre « Settings » de l'icône (tray_settings.go). État reçu en JSON, dernier argument ; choix
// rendu sur une ligne « WSQ-SETTINGS {…} ». Fermée sans « Appliquer » : rien n'est rendu.
import QtQuick
import QtQuick.Controls
import QtQuick.Dialogs
import QtQuick.Layouts

ApplicationWindow {
    id: win

    property var st: JSON.parse(Qt.application.arguments[Qt.application.arguments.length - 1])
    property var roms: st.roms || []
    property var install: []

    function reply(choice) {
        console.info("WSQ-SETTINGS " + JSON.stringify(choice));
        Qt.exit(0);
    }

    function addRom(url) {
        const dir = decodeURIComponent(url.toString().replace(/^file:\/\//, ""));
        if (dir !== "" && roms.indexOf(dir) < 0)
            roms = roms.concat([dir]);
    }

    title: "Settings — wsquashfs-launcher"
    visible: true
    width: Math.min(Math.max(520, footer.implicitWidth), Screen.desktopAvailableWidth)
    height: Math.min(content.implicitHeight + 32 + footer.implicitHeight, Screen.desktopAvailableHeight - 60)
    minimumWidth: 420
    minimumHeight: 320

    Shortcut {
        sequence: "Escape"
        onActivated: Qt.exit(0)
    }

    FolderDialog {
        id: folderDialog

        title: "Dossier roms"
        onAccepted: win.addRom(selectedFolder)
    }

    ScrollView {
        id: scroll

        anchors.fill: parent
        anchors.margins: 16
        contentWidth: availableWidth

        ColumnLayout {
            id: content

            width: scroll.availableWidth
            spacing: 6

            Label {
                text: "Proton par défaut"
                font.bold: true
            }

            ComboBox {
                id: proton

                Layout.fillWidth: true
                Accessible.name: "Proton par défaut"
                model: win.st.families.map(f => f.label + (f.version ? " (" + f.version + ")" : " (à installer)"))
                currentIndex: win.st.families.findIndex(f => f.key === win.st.proton)
            }

            Label {
                Layout.fillWidth: true
                wrapMode: Text.WordWrap
                opacity: 0.7
                text: "Toujours la version la plus récente installée. Un jeu qui impose son Wine ou son Proton n'est pas touché. En changer recalcule les shaders de chaque jeu."
            }

            Label {
                Layout.fillWidth: true
                wrapMode: Text.WordWrap
                visible: win.st.families[proton.currentIndex].key === "proton-cachyos"
                text: "En Big Picture sur le Steam Deck, il est remplacé par GE-Proton ou UMU-Proton : il y donne un écran noir."
            }

            Label {
                Layout.topMargin: 12
                text: "Composants"
                font.bold: true
            }

            Repeater {
                model: win.st.components

                RowLayout {
                    id: row

                    required property var modelData

                    Layout.fillWidth: true

                    CheckBox {
                        Layout.fillWidth: true
                        text: row.modelData.label
                        checked: row.modelData.installed
                        enabled: !row.modelData.installed
                        onToggled: {
                            const others = win.install.filter(c => c !== row.modelData.comp);
                            win.install = checked ? others.concat([row.modelData.comp]) : others;
                        }
                    }

                    Label {
                        opacity: 0.7
                        text: row.modelData.installed ? (row.modelData.version || "installé") : "à installer"
                    }
                }
            }

            Label {
                Layout.topMargin: 12
                text: "Dossiers roms"
                font.bold: true
            }

            Label {
                Layout.fillWidth: true
                visible: win.roms.length === 0
                wrapMode: Text.WordWrap
                opacity: 0.7
                text: "Aucun dossier déclaré : le manager ne peut pas installer de jeu ici."
            }

            Repeater {
                model: win.roms

                RowLayout {
                    id: rom

                    required property string modelData

                    Layout.fillWidth: true

                    Label {
                        Layout.fillWidth: true
                        elide: Text.ElideMiddle
                        text: rom.modelData
                    }

                    Button {
                        text: "Retirer"
                        enabled: win.roms.length > 1
                        onClicked: win.roms = win.roms.filter(d => d !== rom.modelData)
                    }
                }
            }

            Button {
                text: "Ajouter un dossier…"
                onClicked: folderDialog.open()
            }

            CheckBox {
                id: autostart

                Layout.topMargin: 12
                text: "Icône à l'ouverture de session"
                checked: win.st.autostart
            }
        }
    }

    footer: ToolBar {
        // Marges par la barre, qui les compte dans sa taille : dans la rangée, les boutons débordent.
        // Côté par côté : les styles fixent chacun, « padding » serait ignoré.
        topPadding: 6
        bottomPadding: 6
        leftPadding: 6
        rightPadding: 6

        RowLayout {
            anchors.fill: parent

            Button {
                text: "Installation complète…"
                onClicked: win.reply({ "full": true })
            }

            Item {
                Layout.fillWidth: true
            }

            Button {
                text: "Annuler"
                onClicked: Qt.exit(0)
            }

            Button {
                text: "Appliquer"
                highlighted: true
                onClicked: win.reply({
                    "proton": win.st.families[proton.currentIndex].key,
                    "install": win.install,
                    "roms": win.roms,
                    "autostart": autostart.checked
                })
            }
        }
    }
}
