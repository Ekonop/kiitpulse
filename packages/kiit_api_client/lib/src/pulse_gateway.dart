import 'package:kiit_contracts/kiit_contracts.dart';

import 'chat_socket_service.dart';

/// Everything the app needs from the outside world.
///
/// An interface with this few methods is the whole point: the UI cannot grow a
/// dependency on a specific backend shape. Every method is a stream or a
/// future, so demo and live implementations are interchangeable.
abstract interface class PulseGateway {
  // ---- Radar -------------------------------------------------------------

  /// Live radar for a zone. Emits the full sorted list on every change; the
  /// server is responsible for ordering, the client never re-sorts.
  Stream<List<TopicPulse>> watchRadar(CampusZone zone);

  /// One-shot read, used on pull-to-refresh and cold start.
  Future<List<TopicPulse>> fetchRadar(CampusZone zone);

  /// How many students are in a zone right now (the header telemetry).
  Stream<int> watchZonePopulation(CampusZone zone);

  /// Open a new topic node in [zone].
  Future<TopicPulse> createTopic({
    required String title,
    required String description,
    required CampusZone zone,
  });

  // ---- Chat --------------------------------------------------------------

  /// Ephemeral message stream for a topic, newest last.
  Stream<EphemeralMessage> watchMessages(String topicId);

  /// Transport state for a topic room.
  ///
  /// The UI needs this to say "reconnecting" honestly instead of showing a
  /// live-looking room whose socket is actually down. Gateways with no
  /// transport (the demo) emit nothing, which the UI reads as "assume live".
  Stream<SocketStatus> watchSocketStatus(String topicId);

  /// Recent history (last N) for cold open.
  Future<List<EphemeralMessage>> fetchRecentMessages(
    String topicId, {
    int limit = 50,
  });

  /// Send a message. Returns the server-acked message.
  Future<EphemeralMessage> sendMessage({
    required String topicId,
    required String content,
  });

  /// React to a message. Fire-and-forget on the wire.
  Future<void> sendReaction({
    required String topicId,
    required String messageId,
    required String emoji,
  });

  // ---- Voice -------------------------------------------------------------

  /// Mint a LiveKit token for the topic's stage.
  ///
  /// [asSpeaker] must be false for a normal listener: the client cannot grant
  /// itself publish rights. Promotion happens server-side.
  Future<StageToken> mintStageToken({
    required String topicId,
    required bool asSpeaker,
  });

  /// Announce that this student is on a topic's stage.
  ///
  /// Separate from [mintStageToken] because minting happens before a socket
  /// exists; joining is what puts the student on the roster and scores a voice
  /// join on the radar.
  Future<void> joinStage(String topicId);

  /// Announce that this student has left a topic's stage.
  Future<void> leaveStage(String topicId);

  /// Raise / lower a hand on a stage.
  Future<void> setHandRaised({required String topicId, required bool raised});

  /// Who is on the stage right now.
  Stream<List<VoiceParticipant>> watchStage(String topicId);

  // ---- Passport ----------------------------------------------------------

  Future<List<FoilBadge>> fetchBadges(String studentRoll);

  // ---- Session -----------------------------------------------------------

  /// Ask the server to email a one-time code to a campus address.
  /// In demo/dev deployments the challenge carries the code so the UI can
  /// show it; in production [OtpChallenge.devCode] is always null.
  Future<OtpChallenge> requestOtp(String email);

  /// Exchange email + one-time code for a session. An email alone is not
  /// proof of identity: roll numbers are public.
  Future<Session> signIn(String email, String code);

  // ---- Moderation --------------------------------------------------------

  /// Report a message. Three distinct reporters auto-hide it server-side.
  Future<void> reportMessage({
    required String topicId,
    required String messageId,
    required String reportedRoll,
    required String reason,
  });

  /// Block a student: their messages stop reaching this client.
  Future<void> blockUser(String roll);

  Future<void> unblockUser(String roll);

  Future<Set<String>> fetchBlockedRolls();

  /// Delete this student's server-side data (activity, blocks, presence).
  Future<void> deleteAccount();

  // ---- Server config -----------------------------------------------------

  /// Feature flags from the deployment (`GET /config`).
  ///
  /// Voice is the flag that matters: stages exist only when the operator
  /// enabled them AND LiveKit is configured. Callers must treat a failed
  /// fetch as voice-off — the safe default is no voice UI, never a dead
  /// join button.
  Future<ServerConfig> fetchServerConfig();

  void dispose();
}

/// Deployment feature flags, as reported by `GET /config`.
class ServerConfig {
  const ServerConfig({required this.voiceEnabled});

  /// Safe default when the config cannot be fetched.
  static const off = ServerConfig(voiceEnabled: false);

  final bool voiceEnabled;

  factory ServerConfig.fromJson(Map<String, dynamic> json) =>
      ServerConfig(voiceEnabled: json['voice_enabled'] as bool? ?? false);
}

/// The authenticated student.
class Session {
  const Session({
    required this.email,
    required this.rollNumber,
    required this.branchTag,
    required this.token,
    required this.expiresAt,
  });

  final String email;
  final String rollNumber;
  final String branchTag;
  final String token;
  final DateTime expiresAt;

  bool get isValid => DateTime.now().isBefore(expiresAt);
}

/// A pending sign-in code.
class OtpChallenge {
  const OtpChallenge({required this.expiresIn, this.devCode});

  final Duration expiresIn;

  /// Only set by demo/dev deployments with no mailbox. Never in production.
  final String? devCode;
}
