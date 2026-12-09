export type Ruleset = 'osu' | 'taiko' | 'fruits' | 'mania';
export type RulesetVariant = 'vanilla' | 'relax' | 'autopilot';
export type RankingType = 'performance' | 'score';
export type ScoreType = 'best' | 'firsts' | 'recent';
export type BeatmapScoreScope = 'global' | 'country' | 'friends';
export type SearchMode = 'all' | 'user' | 'beatmapset';
export type ScoreSource = 'local' | 'bancho';

export interface ErrorResponse {
  error: string;
}

export interface RegistrationFieldErrors {
  username?: string[];
  user_email?: string[];
  password?: string[];
}

export interface RegistrationErrorResponse {
  form_error: {
    user: RegistrationFieldErrors;
  };
}

export interface RegisterRequest {
  username: string;
  user_email: string;
  password: string;
}

export interface LoginRequest {
  username: string;
  password: string;
}

export interface Country {
  code: string;
  name: string;
}

export interface GradeCounts {
  ssh: number;
  ss: number;
  sh: number;
  s: number;
  a: number;
}

export interface UserStatistics {
  pp: number;
  global_rank: number | null;
  country_rank: number | null;
  hit_accuracy: number;
  play_count: number;
  play_time: number;
  total_score: number;
  ranked_score: number;
  maximum_combo: number;
  total_hits: number;
  replays_watched_by_others: number;
  grade_counts: GradeCounts;
}

export interface ImpersonationInfo {
  bancho_user_id: number;
  bancho_rank: number | null;
  synced_at: string | null;
}

export interface UserCompact {
  id: number;
  username: string;
  country_code: string;
  avatar_url: string;
  is_online: boolean;
  is_restricted: boolean;
  is_supporter: boolean;
  privileges: number;
}

export interface UserExtended extends UserCompact {
  join_date: string;
  country: Country;
  statistics: UserStatistics;
  bonsai_impersonation?: ImpersonationInfo;
}

export interface UserStatisticsWithUser extends UserStatistics {
  user: UserCompact;
}

export interface Rankings {
  ranking: UserStatisticsWithUser[];
  total: number;
}

export interface BeatmapCovers {
  cover: string;
  card: string;
  list: string;
  slimcover: string;
}

export interface Beatmap {
  id: number;
  beatmapset_id: number;
  checksum: string;
  version: string;
  mode: Ruleset;
  mode_int: number;
  status: number;
  difficulty_rating: number;
  cs: number;
  accuracy: number;
  ar: number;
  drain: number;
  bpm: number;
  total_length: number;
  playcount: number;
  passcount: number;
  last_updated: string;
}

export interface BeatmapsetCompact {
  id: number;
  artist: string;
  title: string;
  creator: string;
  status: number;
  has_video: boolean;
  last_updated: string;
  covers: BeatmapCovers;
  preview_url: string;
}

export interface BeatmapsetExtended extends BeatmapsetCompact {
  favourite_count: number;
  rating: number | null;
  beatmaps: Beatmap[];
}

export interface BeatmapExtended extends Beatmap {
  beatmapset: BeatmapsetCompact;
}

export interface Mod {
  acronym: string;
  settings?: Record<string, unknown>;
}

export interface ScoreStatistics {
  great: number;
  ok: number;
  meh: number;
  miss: number;
  good?: number;
  perfect?: number;
}

export interface ScoreWeight {
  percentage: number;
  pp: number;
}

export interface Score {
  id: number;
  user_id: number;
  beatmap_id: number;
  ruleset_id: number;
  rank: string;
  accuracy: number;
  max_combo: number;
  total_score: number;
  legacy_total_score: number;
  pp: number | null;
  passed: boolean;
  is_perfect_combo: boolean;
  has_replay: boolean;
  ended_at: string;
  mods: Mod[];
  statistics: ScoreStatistics;
  weight?: ScoreWeight;
  beatmap?: Beatmap;
  beatmapset?: BeatmapsetCompact;
  user?: UserCompact;
  source?: ScoreSource;
}

export interface BeatmapUserScore {
  position: number;
  score: Score;
}

export interface BeatmapScores {
  scores: Score[];
  user_score?: BeatmapUserScore | null;
}

export interface UserSearchResult {
  data: UserCompact[];
  total: number;
}

export interface BeatmapsetSearchResult {
  data: BeatmapsetExtended[];
  total: number;
}

export interface SearchResult {
  user?: UserSearchResult;
  beatmapset?: BeatmapsetSearchResult;
}

export interface ServerStatus {
  online_users: number;
  registered_users: number;
  total_scores: number;
  active_matches: number;
}
