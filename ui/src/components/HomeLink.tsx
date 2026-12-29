import { Link } from "@tanstack/react-router";
import { useAuth } from "../context/AuthContext";

/** Sends admins to the dashboard and everyone else to their profile. */
export default function HomeLink() {
  const { user } = useAuth();
  return user?.role === "admin"
    ? <Link to="/" className="btn btn-primary">Back to dashboard</Link>
    : <Link to="/profile" className="btn btn-primary">Go to my profile</Link>;
}
