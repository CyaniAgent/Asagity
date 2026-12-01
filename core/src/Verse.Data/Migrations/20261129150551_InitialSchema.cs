using Microsoft.EntityFrameworkCore.Migrations;

#nullable disable

namespace Verse.Data.Migrations
{
    /// <inheritdoc />
    public partial class InitialSchema : Migration
    {
        /// <inheritdoc />
        protected override void Up(MigrationBuilder migrationBuilder)
        {
            migrationBuilder.CreateTable(
                name: "instance_settings",
                columns: table => new
                {
                    id = table.Column<long>(type: "INTEGER", nullable: false)
                        .Annotation("Sqlite:Autoincrement", true),
                    key = table.Column<string>(type: "TEXT", maxLength: 255, nullable: false),
                    value = table.Column<string>(type: "TEXT", nullable: false),
                    description = table.Column<string>(type: "TEXT", nullable: false)
                },
                constraints: table =>
                {
                    table.PrimaryKey("PK_instance_settings", x => x.id);
                });

            migrationBuilder.CreateTable(
                name: "pub_id_changes",
                columns: table => new
                {
                    id = table.Column<string>(type: "TEXT", maxLength: 64, nullable: false),
                    user_id = table.Column<string>(type: "TEXT", maxLength: 64, nullable: false),
                    old_pub_id = table.Column<string>(type: "TEXT", maxLength: 30, nullable: false),
                    new_pub_id = table.Column<string>(type: "TEXT", maxLength: 30, nullable: false),
                    changed_at = table.Column<string>(type: "TEXT", nullable: false)
                },
                constraints: table =>
                {
                    table.PrimaryKey("PK_pub_id_changes", x => x.id);
                });

            migrationBuilder.CreateTable(
                name: "user_groups",
                columns: table => new
                {
                    id = table.Column<string>(type: "TEXT", maxLength: 64, nullable: false),
                    name = table.Column<string>(type: "TEXT", maxLength: 255, nullable: false),
                    code = table.Column<string>(type: "TEXT", maxLength: 64, nullable: false),
                    description = table.Column<string>(type: "TEXT", nullable: false),
                    created_at = table.Column<string>(type: "TEXT", nullable: false)
                },
                constraints: table =>
                {
                    table.PrimaryKey("PK_user_groups", x => x.id);
                });

            migrationBuilder.CreateTable(
                name: "users",
                columns: table => new
                {
                    id = table.Column<string>(type: "TEXT", maxLength: 64, nullable: false),
                    pub_id = table.Column<string>(type: "TEXT", maxLength: 30, nullable: false),
                    name = table.Column<string>(type: "TEXT", maxLength: 255, nullable: false),
                    username = table.Column<string>(type: "TEXT", maxLength: 64, nullable: false),
                    email = table.Column<string>(type: "TEXT", maxLength: 320, nullable: true),
                    passwd_hash = table.Column<string>(type: "TEXT", nullable: false),
                    avatar_url = table.Column<string>(type: "TEXT", nullable: false),
                    description = table.Column<string>(type: "TEXT", nullable: false),
                    user_group_id = table.Column<string>(type: "TEXT", maxLength: 64, nullable: false),
                    follow_requests_enabled = table.Column<bool>(type: "INTEGER", nullable: false),
                    created_at = table.Column<string>(type: "TEXT", nullable: false)
                },
                constraints: table =>
                {
                    table.PrimaryKey("PK_users", x => x.id);
                });

            migrationBuilder.CreateTable(
                name: "auth_devices",
                columns: table => new
                {
                    id = table.Column<string>(type: "TEXT", maxLength: 64, nullable: false),
                    user_id = table.Column<string>(type: "TEXT", maxLength: 64, nullable: false),
                    device_fingerprint = table.Column<string>(type: "TEXT", maxLength: 255, nullable: false),
                    device_name = table.Column<string>(type: "TEXT", maxLength: 255, nullable: true),
                    user_agent = table.Column<string>(type: "TEXT", nullable: true),
                    ip_address = table.Column<string>(type: "TEXT", maxLength: 64, nullable: true),
                    last_seen_at = table.Column<string>(type: "TEXT", nullable: false),
                    trusted_at = table.Column<string>(type: "TEXT", nullable: true),
                    created_at = table.Column<string>(type: "TEXT", nullable: false),
                    updated_at = table.Column<string>(type: "TEXT", nullable: false)
                },
                constraints: table =>
                {
                    table.PrimaryKey("PK_auth_devices", x => x.id);
                    table.ForeignKey(
                        name: "FK_auth_devices_users_user_id",
                        column: x => x.user_id,
                        principalTable: "users",
                        principalColumn: "id",
                        onDelete: ReferentialAction.Cascade);
                });

            migrationBuilder.CreateTable(
                name: "auth_email_challenges",
                columns: table => new
                {
                    id = table.Column<string>(type: "TEXT", maxLength: 64, nullable: false),
                    user_id = table.Column<string>(type: "TEXT", maxLength: 64, nullable: true),
                    email = table.Column<string>(type: "TEXT", maxLength: 320, nullable: false),
                    purpose = table.Column<string>(type: "TEXT", maxLength: 32, nullable: false),
                    code_hash = table.Column<string>(type: "TEXT", nullable: false),
                    device_fingerprint = table.Column<string>(type: "TEXT", maxLength: 255, nullable: true),
                    attempt_count = table.Column<int>(type: "INTEGER", nullable: false, defaultValue: 0),
                    cooldown_until = table.Column<string>(type: "TEXT", nullable: true),
                    resend_available_at = table.Column<string>(type: "TEXT", nullable: true),
                    expires_at = table.Column<string>(type: "TEXT", nullable: false),
                    verified_at = table.Column<string>(type: "TEXT", nullable: true),
                    created_at = table.Column<string>(type: "TEXT", nullable: false)
                },
                constraints: table =>
                {
                    table.PrimaryKey("PK_auth_email_challenges", x => x.id);
                    table.CheckConstraint("CK_auth_email_challenges_purpose", "\"purpose\" IN ('register_with_email', 'login_new_device')");
                    table.ForeignKey(
                        name: "FK_auth_email_challenges_users_user_id",
                        column: x => x.user_id,
                        principalTable: "users",
                        principalColumn: "id",
                        onDelete: ReferentialAction.Cascade);
                });

            migrationBuilder.CreateTable(
                name: "auth_refresh_tokens",
                columns: table => new
                {
                    id = table.Column<string>(type: "TEXT", maxLength: 64, nullable: false),
                    user_id = table.Column<string>(type: "TEXT", maxLength: 64, nullable: false),
                    token_hash = table.Column<string>(type: "char(64)", maxLength: 64, nullable: false),
                    device_id = table.Column<string>(type: "TEXT", maxLength: 64, nullable: true),
                    expires_at = table.Column<string>(type: "TEXT", nullable: false),
                    created_at = table.Column<string>(type: "TEXT", nullable: false),
                    revoked_at = table.Column<string>(type: "TEXT", nullable: true),
                    replaced_by_token_id = table.Column<string>(type: "TEXT", maxLength: 64, nullable: true)
                },
                constraints: table =>
                {
                    table.PrimaryKey("PK_auth_refresh_tokens", x => x.id);
                    table.ForeignKey(
                        name: "FK_auth_refresh_tokens_auth_devices_device_id",
                        column: x => x.device_id,
                        principalTable: "auth_devices",
                        principalColumn: "id",
                        onDelete: ReferentialAction.SetNull);
                    table.ForeignKey(
                        name: "FK_auth_refresh_tokens_users_user_id",
                        column: x => x.user_id,
                        principalTable: "users",
                        principalColumn: "id",
                        onDelete: ReferentialAction.Cascade);
                });

            migrationBuilder.CreateTable(
                name: "auth_registration_intents",
                columns: table => new
                {
                    id = table.Column<string>(type: "TEXT", maxLength: 64, nullable: false),
                    challenge_id = table.Column<string>(type: "TEXT", maxLength: 64, nullable: false),
                    username = table.Column<string>(type: "TEXT", maxLength: 64, nullable: false),
                    email = table.Column<string>(type: "TEXT", maxLength: 320, nullable: false),
                    password_hash = table.Column<string>(type: "TEXT", nullable: false),
                    created_at = table.Column<string>(type: "TEXT", nullable: false)
                },
                constraints: table =>
                {
                    table.PrimaryKey("PK_auth_registration_intents", x => x.id);
                    table.ForeignKey(
                        name: "FK_auth_registration_intents_auth_email_challenges_challenge_id",
                        column: x => x.challenge_id,
                        principalTable: "auth_email_challenges",
                        principalColumn: "id",
                        onDelete: ReferentialAction.Cascade);
                });

            migrationBuilder.CreateIndex(
                name: "IX_auth_devices_user_id",
                table: "auth_devices",
                column: "user_id");

            migrationBuilder.CreateIndex(
                name: "IX_auth_devices_user_id_device_fingerprint",
                table: "auth_devices",
                columns: new[] { "user_id", "device_fingerprint" },
                unique: true);

            migrationBuilder.CreateIndex(
                name: "IX_auth_email_challenges_device_fingerprint",
                table: "auth_email_challenges",
                column: "device_fingerprint");

            migrationBuilder.CreateIndex(
                name: "IX_auth_email_challenges_email_purpose",
                table: "auth_email_challenges",
                columns: new[] { "email", "purpose" });

            migrationBuilder.CreateIndex(
                name: "IX_auth_email_challenges_expires_at",
                table: "auth_email_challenges",
                column: "expires_at");

            migrationBuilder.CreateIndex(
                name: "IX_auth_email_challenges_user_id",
                table: "auth_email_challenges",
                column: "user_id");

            migrationBuilder.CreateIndex(
                name: "IX_auth_refresh_tokens_device_id",
                table: "auth_refresh_tokens",
                column: "device_id");

            migrationBuilder.CreateIndex(
                name: "IX_auth_refresh_tokens_expires_at",
                table: "auth_refresh_tokens",
                column: "expires_at");

            migrationBuilder.CreateIndex(
                name: "IX_auth_refresh_tokens_token_hash",
                table: "auth_refresh_tokens",
                column: "token_hash",
                unique: true);

            migrationBuilder.CreateIndex(
                name: "IX_auth_refresh_tokens_user_id",
                table: "auth_refresh_tokens",
                column: "user_id");

            migrationBuilder.CreateIndex(
                name: "IX_auth_registration_intents_challenge_id",
                table: "auth_registration_intents",
                column: "challenge_id",
                unique: true);

            migrationBuilder.CreateIndex(
                name: "IX_instance_settings_key",
                table: "instance_settings",
                column: "key",
                unique: true);

            migrationBuilder.CreateIndex(
                name: "IX_user_groups_code",
                table: "user_groups",
                column: "code",
                unique: true);

            migrationBuilder.CreateIndex(
                name: "IX_users_pub_id",
                table: "users",
                column: "pub_id",
                unique: true);

            migrationBuilder.CreateIndex(
                name: "IX_users_username",
                table: "users",
                column: "username",
                unique: true);
        }

        /// <inheritdoc />
        protected override void Down(MigrationBuilder migrationBuilder)
        {
            migrationBuilder.DropTable(
                name: "auth_refresh_tokens");

            migrationBuilder.DropTable(
                name: "auth_registration_intents");

            migrationBuilder.DropTable(
                name: "instance_settings");

            migrationBuilder.DropTable(
                name: "pub_id_changes");

            migrationBuilder.DropTable(
                name: "user_groups");

            migrationBuilder.DropTable(
                name: "auth_devices");

            migrationBuilder.DropTable(
                name: "auth_email_challenges");

            migrationBuilder.DropTable(
                name: "users");
        }
    }
}
